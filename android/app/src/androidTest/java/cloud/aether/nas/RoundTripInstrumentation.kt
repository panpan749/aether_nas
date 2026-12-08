package cloud.aether.nas

import android.app.Activity
import android.app.Instrumentation
import android.content.ContentValues
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.provider.MediaStore
import java.security.MessageDigest
import java.util.UUID

/** Uses real SAF-readable content and WorkManager against a disposable Aether server. */
class RoundTripInstrumentation : Instrumentation() {
    private lateinit var args: Bundle

    override fun onCreate(arguments: Bundle) {
        super.onCreate(arguments)
        args = arguments
        start()
    }

    override fun onStart() {
        val c = targetContext
        val created = mutableListOf<Uri>()
        val result = Bundle()
        try {
            val server = args.getString("server")!!
            val username =
                requireNotNull(args.getString("username")) { "Pass the test server username" }
            val password =
                requireNotNull(args.getString("password")) { "Pass the test server password" }
            val cloud = Cloud.connect(c, server, username, password)
            kotlinx.coroutines.runBlocking {
                for (streams in listOf(1, 4)) {
                    check(measureDownload(cloud, streams) {} > 0)
                }
            }
            startActivitySync(
                Intent(c, MainActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)
            )
            fun blob(name: String): Uri {
                val values =
                    ContentValues().apply {
                        put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                        put(MediaStore.MediaColumns.MIME_TYPE, "application/octet-stream")
                    }
                val uri =
                    c.contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)!!
                created.add(uri)
                return uri
            }
            fun hash(uri: Uri): String {
                val digest = MessageDigest.getInstance("SHA-256")
                val buf = ByteArray(65536)
                c.contentResolver.openInputStream(uri)!!.use { input ->
                    while (true) {
                        val n = input.read(buf)
                        if (n < 0) break
                        digest.update(buf, 0, n)
                    }
                }
                return digest.digest().joinToString("") { "%02x".format(it) }
            }
            fun waitFor(ids: List<String>) {
                val end = System.currentTimeMillis() + 150000
                while (System.currentTimeMillis() < end) {
                    val jobs = ids.map { Jobs.get(c, it)!! }
                    val failed = jobs.firstOrNull { it.text("status") == "failed" }
                    check(failed == null) { failed?.text("error") ?: "Failed" }
                    if (jobs.all { it.text("status") == "complete" }) return
                    Thread.sleep(250)
                }
                error("Timed out: " + ids.map { Jobs.get(c, it)?.text("status") })
            }
            val sources =
                (1..2).map { i ->
                    val uri = blob("aether-qa-" + UUID.randomUUID() + ".bin")
                    val buffer = ByteArray(65536) { (it + i).toByte() }
                    c.contentResolver.openOutputStream(uri)!!.use { out ->
                        repeat(145) { out.write(buffer) }
                    }
                    uri
                }
            val targets =
                cloud.obj("overview").getJSONArray("roots").objects().map {
                    it.getString("dataRoot")
                }
            check(targets.size == 2) { "Expected two disposable hosted directories" }
            val uploads =
                sources.mapIndexed { i, uri ->
                    Jobs.upload(c, uri, targets[i], fromPicker = i == 0)
                }
            waitFor(uploads)
            val staged = Jobs.get(c, uploads[0])!!.text("staged")
            check(
                staged.isNotBlank() && !java.io.File(c.filesDir, "upload-staging/$staged").exists()
            ) {
                "A transient source must be staged for the worker and released after upload"
            }
            val commonName = "aether-same-" + UUID.randomUUID() + ".bin"
            val downloads =
                uploads.mapIndexed { i, id ->
                    val session =
                        cloud.obj("uploads/" + Jobs.get(c, id)!!.text("serverId") + "/status")
                    check(session.getInt("chunks") > 1)
                    check(session.getString("root") == targets[i])
                    val file =
                        cloud.obj("files/" + session.getString("fileId")).getJSONObject("file")
                    check(file.getString("root") == targets[i])
                    Jobs.download(c, file.put("name", commonName))
                }
            waitFor(downloads)
            val destinations =
                downloads.map { id ->
                    Uri.parse(Jobs.get(c, id)!!.getString("uri")).also { created.add(it) }
                }
            val names =
                destinations.map { uri ->
                    c.contentResolver
                        .query(
                            uri,
                            arrayOf(
                                MediaStore.MediaColumns.DISPLAY_NAME,
                                MediaStore.MediaColumns.RELATIVE_PATH,
                                MediaStore.MediaColumns.IS_PENDING,
                            ),
                            null,
                            null,
                            null,
                        )!!
                        .use {
                            check(
                                it.moveToFirst() &&
                                    it.getString(1) == "Download/Aether/" &&
                                    it.getInt(2) == 0
                            )
                            it.getString(0)
                        }
                }
            check(names.distinct().size == 2) { "Duplicate names must have separate files" }
            kotlinx.coroutines.runBlocking { Jobs.remove(c, Jobs.get(c, downloads.first())!!) }
            check(sources.map(::hash) == destinations.map(::hash)) { "Downloaded bytes differ" }
            try {
                verifySlowDownload(c, blob("aether-slow-" + UUID.randomUUID() + ".bin"))
            } finally {
                Cloud.connect(c, server, username, password)
            }
            val changed = cloud.changePassword(c, password, "temporary-" + args.hashCode())
            check(
                runCatching { cloud.obj("overview") }
                    .exceptionOrNull()
                    .let { it is ApiFailure && it.status == 401 }
            )
            check(changed.obj("overview").getString("username") == username)
            val restored = changed.changePassword(c, "temporary-" + args.hashCode(), password)
            check(restored.obj("overview").getString("username") == username)
            result.putString(
                "stream",
                "Both speed measurements and password rotation passed. Two WorkManager uploads reached separate hosted directories. Both ranged downloads passed SHA-256 verification. Public Download/Aether paths, unique names, retention after task removal, transient picker access and legacy destination retry passed.",
            )
            finish(Activity.RESULT_OK, result)
        } catch (e: Throwable) {
            result.putString("stream", e.stackTraceToString())
            finish(Activity.RESULT_CANCELED, result)
        } finally {
            created.forEach { runCatching { c.contentResolver.delete(it, null, null) } }
        }
    }
}
