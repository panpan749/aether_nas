package cloud.aether.nas

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.Build
import android.os.SystemClock
import android.provider.OpenableColumns
import androidx.core.app.NotificationCompat
import androidx.work.*
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.security.MessageDigest
import java.util.UUID
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.*
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.json.JSONObject

object Jobs {
    private fun prefs(c: Context) = c.getSharedPreferences("transfers", 0)

    private var stagingChecked = false

    @Synchronized
    fun cleanInterruptedCopies(c: Context) {
        if (stagingChecked) return
        val dir = File(c.filesDir, "upload-staging")
        val copies =
            dir.listFiles { f -> f.name.startsWith("upload-") && f.name.endsWith(".part") }
                .orEmpty()
        if (copies.isNotEmpty()) {
            val needed =
                list(c).filter { it.text("status") != "complete" }.map { it.text("staged") }.toSet()
            copies.filterNot { it.name in needed }.forEach { it.delete() }
        }
        stagingChecked = true
    }

    @Synchronized
    fun get(c: Context, id: String): JSONObject? = prefs(c).getString(id, null)?.let(::JSONObject)

    @Synchronized
    fun edit(c: Context, id: String, update: (JSONObject) -> Unit) {
        val j = get(c, id) ?: return
        update(j)
        prefs(c).edit().putString(id, j.toString()).commit()
    }

    @Synchronized
    fun list(c: Context) =
        prefs(c)
            .all
            .values
            .mapNotNull { runCatching { JSONObject(it.toString()) }.getOrNull() }
            .sortedByDescending { it.optLong("created") }

    private fun add(c: Context, j: JSONObject): String {
        val id = UUID.randomUUID().toString()
        j.put("id", id)
            .put("status", "queued")
            .put("created", System.currentTimeMillis())
            .put("address", Cloud.from(c).address)
        prefs(c).edit().putString(id, j.toString()).commit()
        schedule(c, id)
        return id
    }

    fun upload(c: Context, uri: Uri, root: String, fromPicker: Boolean = false): String {
        require(root.isNotBlank()) { "请选择上传目录" }
        val resolver = c.contentResolver
        val meta =
            resolver
                .query(
                    uri,
                    arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE),
                    null,
                    null,
                    null,
                )
                ?.use { q ->
                    if (!q.moveToFirst()) return@use null
                    val name = q.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                    val size = q.getColumnIndex(OpenableColumns.SIZE)
                    (if (name >= 0) q.getString(name) else null) to
                        (if (size >= 0 && !q.isNull(size)) q.getLong(size) else -1L)
                }
        val name = meta?.first ?: uri.lastPathSegment?.substringAfterLast('/') ?: "upload"
        val size =
            meta?.second?.takeIf { it >= 0 }
                ?: runCatching { resolver.openAssetFileDescriptor(uri, "r")?.use { it.length } }
                    .getOrNull()
                ?: -1L
        val job = JSONObject().put("direction", "upload").put("root", root).put("name", name)
        if (size >= 0)
            synchronized(this) {
                val persistent =
                    !fromPicker ||
                        runCatching {
                                resolver.takePersistableUriPermission(
                                    uri,
                                    Intent.FLAG_GRANT_READ_URI_PERMISSION,
                                )
                            }
                            .isSuccess
                if (persistent)
                    return add(
                        c,
                        job.put("uri", uri.toString())
                            .put("size", size)
                            .put("pickedGrant", fromPicker),
                    )
            }
        // Some system pickers only grant temporary access or return streams of unknown length.
        cleanInterruptedCopies(c)
        val staging = File(c.filesDir, "upload-staging").apply { mkdirs() }
        val copy = File.createTempFile("upload-", ".part", staging)
        try {
            val length =
                resolver.openInputStream(uri)?.use { input ->
                    copy.outputStream().use { input.copyTo(it) }
                } ?: throw IOException("无法读取所选文件")
            return add(
                c,
                job.put("uri", Uri.fromFile(copy).toString())
                    .put("size", length)
                    .put("staged", copy.name),
            )
        } catch (e: Exception) {
            copy.delete()
            throw e
        }
    }

    @Synchronized
    fun releaseSource(c: Context, j: JSONObject) {
        if (j.has("staged"))
            File(File(c.filesDir, "upload-staging"), j.getString("staged")).delete()
        if (
            j.optBoolean("pickedGrant") &&
                list(c).none {
                    it.text("id") != j.text("id") &&
                        it.text("uri") == j.text("uri") &&
                        it.text("status") != "complete"
                }
        ) {
            runCatching {
                c.contentResolver.releasePersistableUriPermission(
                    Uri.parse(j.text("uri")),
                    Intent.FLAG_GRANT_READ_URI_PERMISSION,
                )
            }
        }
    }

    fun download(c: Context, f: JSONObject, uri: Uri? = null) =
        add(
            c,
            JSONObject()
                .put("direction", "download")
                .put("fileId", f.getString("id"))
                .put("name", f.getString("name"))
                .put("size", f.getLong("size"))
                .put("hash", f.text("hash"))
                .put("etag", f.text("etag"))
                .put("mime", f.text("mime").ifBlank { "application/octet-stream" })
                .put("managed", uri == null)
                .put("uri", uri?.toString()),
        )

    fun schedule(c: Context, id: String) {
        val req =
            OneTimeWorkRequestBuilder<TransferWorker>()
                .setInputData(workDataOf("id" to id))
                .setConstraints(
                    Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()
                )
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 15, TimeUnit.SECONDS)
                .addTag("aether-transfer")
                .build()
        edit(c, id) { it.put("workId", req.id.toString()) }
        WorkManager.getInstance(c)
            .enqueueUniqueWork("transfer-$id", ExistingWorkPolicy.REPLACE, req)
    }

    suspend fun pause(c: Context, j: JSONObject) {
        val id = j.getString("id")
        synchronized(this) {
            val latest = get(c, id) ?: return
            if (latest.text("status") == "complete") return
            edit(c, id) { it.put("status", "paused").put("speed", 0) }
        }
        WorkManager.getInstance(c).cancelUniqueWork("transfer-$id")
        if (j.has("serverId")) Cloud.from(c).raw("uploads/" + j.text("serverId") + "/pause", "POST")
    }

    fun resume(c: Context, j: JSONObject) {
        edit(c, j.text("id")) { it.put("status", "queued").remove("error") }
        schedule(c, j.text("id"))
    }

    suspend fun remove(c: Context, j: JSONObject) {
        val id = j.text("id")
        pause(c, j)
        if (j.has("serverId")) Cloud.from(c).raw("uploads/" + j.text("serverId"), "DELETE")
        synchronized(this) {
            val latest = get(c, id) ?: return
            if (
                latest.optBoolean("managed") &&
                    latest.has("uri") &&
                    latest.text("status") != "complete"
            ) {
                val uri = Uri.parse(latest.text("uri"))
                if (PhoneDownloads.published(c, uri) == false)
                    c.contentResolver.delete(uri, null, null)
            }
            prefs(c).edit().remove(id).commit()
            releaseSource(c, latest)
        }
        File(c.filesDir, "parts/$id").deleteRecursively()
    }
}

private class TransferGate(initial: Int) {
    @Volatile var limit = initial
    private var active = 0

    @Synchronized
    private fun acquire(): Boolean {
        if (active >= limit) return false
        active++
        return true
    }

    suspend fun <T> withPermit(action: suspend () -> T): T {
        while (!acquire()) delay(40)
        try {
            return action()
        } finally {
            synchronized(this) { active-- }
        }
    }
}

internal suspend fun <T> Call.readResponse(read: (Response) -> T): T =
    suspendCancellableCoroutine { continuation ->
        continuation.invokeOnCancellation { cancel() }
        enqueue(
            object : Callback {
                override fun onFailure(call: Call, e: IOException) {
                    if (continuation.isActive) continuation.resumeWithException(e)
                }

                override fun onResponse(call: Call, response: Response) {
                    try {
                        val value = response.use(read)
                        if (continuation.isActive) continuation.resume(value)
                    } catch (e: Exception) {
                        if (continuation.isActive) continuation.resumeWithException(e)
                    }
                }
            }
        )
    }

class TransferWorker(private val c: Context, params: WorkerParameters) :
    CoroutineWorker(c, params) {
    companion object {
        private val fileSlots = TransferGate(3)
        private val netSlots = TransferGate(8)
    }

    private val jobId = inputData.getString("id")!!
    private val progressLock = Any()
    private var lastAt = 0L
    private var lastTransferred = 0L

    private fun updateJob(change: (JSONObject) -> Unit) {
        Jobs.edit(c, jobId) { current ->
            if (
                current.optString("workId", id.toString()) == id.toString() &&
                    current.text("status") != "paused"
            )
                change(current)
        }
    }

    override suspend fun doWork(): Result =
        withContext(Dispatchers.IO) {
            val j = Jobs.get(c, jobId) ?: return@withContext Result.success()
            if (
                j.text("status") in listOf("paused", "complete") ||
                    j.optString("workId", id.toString()) != id.toString()
            )
                return@withContext Result.success()
            try {
                val cloud = Cloud.from(c)
                require(cloud.signedIn) { "请在设置中登录后重试" }
                require(cloud.address == j.text("address")) { "请连接任务原来的服务器" }
                val conf = cloud.obj("settings")
                fileSlots.limit = conf.optInt("parallel", 3).coerceIn(1, 8)
                netSlots.limit = conf.optInt("connections", 8).coerceIn(1, 16)
                fileSlots.withPermit {
                    setForeground(notice(j.text("name"), 0))
                    updateJob {
                        it.put("status", "running").put("phase", "network").put("speed", 0)
                        it.remove("error")
                    }
                    if (j.text("direction") == "upload") upload(cloud, j, conf)
                    else download(cloud, j, conf)
                    updateJob {
                        if (it.optBoolean("managed"))
                            PhoneDownloads.publish(c, Uri.parse(it.getString("uri")))
                        it.put("status", "complete").put("done", j.getLong("size")).put("speed", 0)
                        it.remove("phase")
                    }
                    if (Jobs.get(c, jobId)?.text("status") == "complete") {
                        if (j.text("direction") == "upload") Jobs.releaseSource(c, j)
                        else File(c.filesDir, "parts/$jobId").deleteRecursively()
                    }
                }
                Result.success()
            } catch (e: CancellationException) {
                updateJob {
                    if (it.text("status") == "running") it.put("status", "queued").put("speed", 0)
                }
                throw e
            } catch (e: Exception) {
                val retry =
                    e is IOException &&
                        (e !is ApiFailure || e.status == 429 || e.status >= 500) &&
                        runAttemptCount < 5
                updateJob {
                    it.put("status", if (retry) "queued" else "failed")
                        .put("error", e.message ?: "传输失败")
                        .put("speed", 0)
                }
                if (retry) Result.retry() else Result.failure()
            }
        }

    private fun notice(name: String, pct: Int): ForegroundInfo {
        val nm = c.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(
            NotificationChannel("transfers", "文件传输", NotificationManager.IMPORTANCE_LOW)
        )
        val notification =
            NotificationCompat.Builder(c, "transfers")
                .setSmallIcon(android.R.drawable.stat_sys_download)
                .setContentTitle(name)
                .setContentText("Aether NAS · $pct%")
                .setProgress(100, pct, false)
                .setOnlyAlertOnce(true)
                .setOngoing(true)
                .build()
        val id = jobId.hashCode() and 0x7fffffff
        return if (Build.VERSION.SDK_INT >= 29)
            ForegroundInfo(id, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
        else ForegroundInfo(id, notification)
    }

    private suspend fun report(j: JSONObject, done: Long, transferred: Long = done) {
        val size = j.getLong("size")
        val now = SystemClock.elapsedRealtime()
        val pct =
            synchronized(progressLock) {
                if (now - lastAt < 400 && done < size) return
                val rate =
                    if (lastAt == 0L) 0
                    else
                        (transferred - lastTransferred).coerceAtLeast(0) * 1000 /
                            (now - lastAt).coerceAtLeast(1)
                lastAt = now
                lastTransferred = transferred
                updateJob { it.put("done", done).put("speed", rate) }
                if (size == 0L) 100 else (done * 100 / size).toInt()
            }
        setForeground(notice(j.text("name"), pct))
        setProgress(workDataOf("done" to done))
    }

    private suspend fun parallel(indices: List<Int>, workers: Int, run: suspend (Int) -> Unit) =
        coroutineScope {
            val next = java.util.concurrent.atomic.AtomicInteger(0)
            List(minOf(indices.size, workers.coerceIn(1, 8))) {
                    launch {
                        while (isActive) {
                            val n = next.getAndIncrement()
                            if (n >= indices.size) break
                            netSlots.withPermit {
                                var attempt = 0
                                while (true) {
                                    try {
                                        run(indices[n])
                                        break
                                    } catch (e: IOException) {
                                        if (
                                            (e is ApiFailure &&
                                                e.status < 500 &&
                                                e.status != 429) || ++attempt > 3
                                        )
                                            throw e
                                        delay(300L shl attempt)
                                    }
                                }
                            }
                        }
                    }
                }
                .joinAll()
        }

    private fun readPart(uri: Uri, offset: Long, length: Int): ByteArray {
        fun read(input: InputStream): ByteArray {
            val bytes = ByteArray(length)
            var n = 0
            while (n < length) {
                val r = input.read(bytes, n, length - n)
                if (r < 0) throw IOException("源文件已改变")
                n += r
            }
            return bytes
        }
        val descriptor =
            c.contentResolver.openAssetFileDescriptor(uri, "r") ?: throw IOException("无法打开源文件")
        descriptor.use { afd ->
            afd.createInputStream().use { stream ->
                val seekable =
                    runCatching { stream.channel.position(afd.startOffset + offset) }.isSuccess
                if (seekable) return read(stream)
            }
        }
        return c.contentResolver.openInputStream(uri)!!.use { input ->
            var left = offset
            while (left > 0) {
                val skipped = input.skip(left)
                if (skipped == 0L) {
                    if (input.read() < 0) throw IOException("源文件已截断")
                    left--
                } else left -= skipped
            }
            read(input)
        }
    }

    private suspend fun upload(cloud: Cloud, j: JSONObject, conf: JSONObject) {
        var session =
            if (j.has("serverId")) cloud.obj("uploads/" + j.text("serverId") + "/status")
            else
                cloud.obj(
                    "uploads/init",
                    "POST",
                    JSONObject()
                        .put("name", j.text("name"))
                        .put("size", j.getLong("size"))
                        .put("root", j.optString("root", "data")),
                )
        val id = session.getString("id")
        Jobs.edit(c, jobId) { it.put("serverId", id).put("root", session.text("root")) }
        if (session.text("status") in listOf("completed", "skipped")) return
        if (session.text("status") == "paused") session = cloud.obj("uploads/$id/resume", "POST")
        val chunk = session.getLong("chunkSize")
        val total = session.getInt("chunks")
        val complete =
            session.getJSONArray("completed").let { a -> List(a.length()) { a.getInt(it) }.toSet() }
        val done = AtomicLong(session.getLong("done"))
        val size = j.getLong("size")
        val uri = Uri.parse(j.text("uri"))
        report(j, done.get())
        parallel(
            (0 until total).filterNot(complete::contains),
            minOf(conf.optInt("perFile", 4), conf.optInt("connections", 8)),
        ) { i ->
            val offset = i * chunk
            val bytes = readPart(uri, offset, minOf(chunk, size - offset).toInt())
            val digest =
                MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") {
                    "%02x".format(it)
                }
            val req =
                cloud
                    .request("uploads/$id/chunks/$i")
                    .header("X-Chunk-SHA256", digest)
                    .put(bytes.toRequestBody("application/octet-stream".toMediaType()))
                    .build()
            Cloud.http.newCall(req).readResponse {
                it.header("X-Aether-Connections")?.toIntOrNull()?.let { limit ->
                    netSlots.limit = limit.coerceIn(1, conf.optInt("connections", 8))
                }
                if (!it.isSuccessful) throw ApiFailure(it.code, "分块 " + i + " · HTTP " + it.code)
            }
            report(j, done.addAndGet(bytes.size.toLong()))
        }
        cloud.obj("uploads/$id/complete", "POST")
    }

    private suspend fun download(cloud: Cloud, j: JSONObject, conf: JSONObject) {
        val dir = File(c.filesDir, "parts/$jobId").apply { mkdirs() }
        dir.listFiles { file -> file.name.endsWith(".tmp") }?.forEach { it.delete() }
        val size = j.getLong("size")
        val chunk = j.optLong("chunkSize", conf.optLong("chunkMB", 8) * 1048576L)
        Jobs.edit(c, jobId) { it.put("chunkSize", chunk) }
        val n = ((size + chunk - 1) / chunk).toInt()
        fun length(i: Int) = minOf(chunk, size - i * chunk)
        val done = AtomicLong(0)
        val missing =
            (0 until n).filter { i ->
                val part = File(dir, i.toString())
                if (part.isFile && part.length() == length(i)) {
                    done.addAndGet(part.length())
                    false
                } else true
            }
        val transferred = AtomicLong(0)
        report(j, done.get(), 0)
        val revision =
            j.text("etag").ifBlank {
                j.text("hash").takeIf { it.isNotBlank() }?.let { "\"$it\"" }.orEmpty()
            }
        coroutineScope {
            val ticker = launch {
                while (isActive) {
                    delay(500)
                    report(j, done.get(), transferred.get())
                }
            }
            try {
                parallel(
                    missing,
                    minOf(conf.optInt("perFile", 4), conf.optInt("connections", 8)),
                ) { i ->
                    val start = i * chunk
                    val end = start + length(i) - 1
                    val req =
                        cloud
                            .request("downloads/" + j.text("fileId"))
                            .header("Range", "bytes=$start-$end")
                            .apply { if (revision.isNotEmpty()) header("If-Range", revision) }
                            .build()
                    Cloud.http.newCall(req).readResponse { r ->
                        if (!r.isSuccessful) throw ApiFailure(r.code, "下载请求失败（HTTP ${r.code}）")
                        if (
                            r.code != 206 ||
                                r.header("Content-Range") != "bytes $start-$end/$size" ||
                                (revision.isNotEmpty() && r.header("ETag") != revision)
                        )
                            throw ApiFailure(r.code, "下载范围或文件版本已改变，请重新添加任务")
                        writeDownloadPart(
                            r.body!!.byteStream(),
                            File(dir, i.toString()),
                            length(i),
                            done,
                            transferred,
                        )
                    }
                }
            } finally {
                ticker.cancelAndJoin()
            }
        }
        val expectedHash = j.text("hash")
        if (expectedHash.isNotEmpty()) {
            updateJob { it.put("done", size).put("speed", 0).put("phase", "verifying") }
            val md = MessageDigest.getInstance("SHA-256")
            val buffer = ByteArray(65536)
            for (i in 0 until n) {
                File(dir, i.toString()).inputStream().use { stream ->
                    while (true) {
                        currentCoroutineContext().ensureActive()
                        val len = stream.read(buffer)
                        if (len < 0) break
                        md.update(buffer, 0, len)
                    }
                }
            }
            val hash = md.digest().joinToString("") { "%02x".format(it) }
            require(hash == expectedHash) { "下载完整性校验失败" }
        }
        var target: Uri? = null
        var published = false
        updateJob { current ->
            current.put("done", size).put("speed", 0).put("phase", "saving")
            target = current.text("uri").takeIf { it.isNotBlank() }?.let(Uri::parse)
            if (current.optBoolean("managed")) {
                val state = target?.let { PhoneDownloads.published(c, it) }
                if (state == null) {
                    target = PhoneDownloads.create(c, current.text("name"), current.text("mime"))
                    current.put("uri", target.toString())
                }
                published = state == true
            }
        }
        if (published) return
        val out =
            c.contentResolver.openOutputStream(
                target ?: throw CancellationException("任务已移除或暂停"),
                "wt",
            ) ?: throw IOException("目标目录不可写")
        out.use { dest ->
            val buffer = ByteArray(64 * 1024)
            for (i in 0 until n) {
                File(dir, i.toString()).inputStream().use { input ->
                    while (true) {
                        currentCoroutineContext().ensureActive()
                        val read = input.read(buffer)
                        if (read < 0) break
                        dest.write(buffer, 0, read)
                    }
                }
            }
        }
    }

    private fun writeDownloadPart(
        input: InputStream,
        part: File,
        length: Long,
        done: AtomicLong,
        transferred: AtomicLong,
    ) {
        val tmp = File.createTempFile("part-${part.name}-", ".tmp", part.parentFile)
        var received = 0L
        var committed = false
        try {
            tmp.outputStream().use { out ->
                val buffer = ByteArray(64 * 1024)
                while (true) {
                    val n = input.read(buffer)
                    if (n < 0) break
                    if (received + n > length) throw IOException("下载分块长度不匹配")
                    out.write(buffer, 0, n)
                    received += n
                    done.addAndGet(n.toLong())
                    transferred.addAndGet(n.toLong())
                }
            }
            if (received != length || !tmp.renameTo(part)) throw IOException("下载分块未完整保存")
            committed = true
        } finally {
            // The rate includes all traffic. Only complete parts survive a retry or restart.
            if (!committed) {
                done.addAndGet(-received)
                tmp.delete()
            }
        }
    }
}
