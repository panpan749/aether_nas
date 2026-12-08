package cloud.aether.nas

import android.content.Context
import android.net.Uri
import android.os.SystemClock
import java.net.InetAddress
import java.net.ServerSocket
import java.net.SocketException
import java.security.MessageDigest
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import org.json.JSONObject

/** Hold the first range open until its partial progress is visible, then interrupt it once. */
fun verifySlowDownload(context: Context, dest: Uri) {
    val payload = ByteArray(512 * 1024) { (it % 251).toByte() }
    val prefix = 128 * 1024
    val sent = CountDownLatch(1)
    val release = CountDownLatch(1)
    val requests = AtomicInteger()
    val listener = ServerSocket(0, 8, InetAddress.getByName("127.0.0.1"))
    val server =
        thread(isDaemon = true) {
            try {
                while (!listener.isClosed) {
                    listener.accept().use { socket ->
                        val input = socket.getInputStream().bufferedReader()
                        val request = input.readLine().orEmpty()
                        val headers =
                            generateSequence { input.readLine() }
                                .takeWhile { it.isNotEmpty() }
                                .toList()
                        val out = socket.getOutputStream()
                        if (request.startsWith("POST /api/v1/auth ")) {
                            val length =
                                headers
                                    .first { it.startsWith("Content-Length:", true) }
                                    .substringAfter(':')
                                    .trim()
                                    .toInt()
                            repeat(length) { check(input.read() >= 0) }
                            val body = """{"username":"fixture-user"}"""
                            out.write(
                                ("HTTP/1.1 200 OK\r\nSet-Cookie: aether_session=fixture; Path=/api; HttpOnly\r\n" +
                                        "Content-Length: ${body.length}\r\nConnection: close\r\n\r\n$body")
                                    .toByteArray()
                            )
                            return@use
                        }
                        if (!request.startsWith("GET /api/v1/downloads/fixture ")) {
                            val body = "{}"
                            out.write(
                                "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\n$body"
                                    .toByteArray()
                            )
                            return@use
                        }
                        check(
                            headers.any {
                                it.equals("Range: bytes=0-${payload.lastIndex}", ignoreCase = true)
                            }
                        )
                        out.write(
                            ("HTTP/1.1 206 Partial Content\r\nContent-Range: bytes 0-${payload.lastIndex}/${payload.size}\r\n" +
                                    "ETag: \"fixture\"\r\nContent-Length: ${payload.size}\r\nConnection: close\r\n\r\n")
                                .toByteArray()
                        )
                        if (requests.incrementAndGet() == 1) {
                            out.write(payload, 0, prefix)
                            out.flush()
                            sent.countDown()
                            release.await(12, TimeUnit.SECONDS)
                        } else {
                            out.write(payload)
                        }
                    }
                }
            } catch (e: SocketException) {
                if (!listener.isClosed) throw e
            }
        }
    try {
        Cloud.connect(context, "http://127.0.0.1:${listener.localPort}", "fixture-user", "fixture")
        val sha =
            MessageDigest.getInstance("SHA-256").digest(payload).joinToString("") {
                "%02x".format(it)
            }
        val file =
            JSONObject()
                .put("id", "fixture")
                .put("name", "slow.bin")
                .put("size", payload.size)
                .put("hash", sha)
                .put("etag", "\"fixture\"")
        val jobId = Jobs.download(context, file, dest)
        check(sent.await(25, TimeUnit.SECONDS)) { "Worker did not request the first range" }
        val deadline = SystemClock.elapsedRealtime() + 6000
        var visible = false
        while (SystemClock.elapsedRealtime() < deadline) {
            val job = Jobs.get(context, jobId)!!
            if (job.optLong("done") == prefix.toLong() && job.optLong("speed") > 0) {
                visible = true
                break
            }
            Thread.sleep(50)
        }
        check(visible) { "No byte count or speed was published while the first range was open" }
        release.countDown()
        val end = SystemClock.elapsedRealtime() + 25000
        while (true) {
            val job = Jobs.get(context, jobId)!!
            check(job.optLong("done") in 0L..payload.size.toLong()) {
                "Retried bytes counted twice"
            }
            check(job.text("status") != "failed") { job.text("error") }
            if (job.text("status") == "complete") break
            check(SystemClock.elapsedRealtime() < end) { "Download failed to finish after retry" }
            Thread.sleep(100)
        }
        check(requests.get() >= 2)
        check(
            context.contentResolver
                .openInputStream(dest)!!
                .use { it.readBytes() }
                .contentEquals(payload)
        )
    } finally {
        release.countDown()
        listener.close()
        server.join(2000)
    }
}
