package cloud.aether.nas

import android.os.SystemClock
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import java.io.IOException
import java.net.SocketTimeoutException
import java.util.Locale
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.*

private const val sampleSize = 6 * 1024 * 1024
private val speedClient = Cloud.http.newBuilder().readTimeout(90, TimeUnit.SECONDS).build()

internal suspend fun measureDownload(cloud: Cloud, streams: Int, progress: (Long) -> Unit): Double =
    coroutineScope {
        require(streams == 1 || streams == 4)
        val length = sampleSize / streams
        val received = AtomicLong()
        val started = SystemClock.elapsedRealtimeNanos()
        val ticker = launch {
            while (isActive) {
                delay(125)
                progress(received.get())
            }
        }
        try {
            (0 until streams)
                .map { i ->
                    async {
                        val first = i * length
                        val last = first + length - 1
                        val req =
                            cloud
                                .request("speedtest")
                                .header("Range", "bytes=$first-$last")
                                .header("Accept-Encoding", "identity")
                                .header("Cache-Control", "no-cache")
                                .build()
                        speedClient.newCall(req).readResponse { res ->
                            if (res.code == 401) throw ApiFailure(401, "登录已过期，请重新登录")
                            if (
                                res.code != 206 ||
                                    res.header("Content-Range") != "bytes $first-$last/$sampleSize"
                            )
                                throw IOException("服务端未返回预期的测速分段")
                            val buffer = ByteArray(64 * 1024)
                            var count = 0
                            val input = res.body?.byteStream() ?: throw IOException("测速响应为空")
                            while (true) {
                                val n = input.read(buffer)
                                if (n < 0) break
                                count += n
                                received.addAndGet(n.toLong())
                            }
                            if (count != length) throw IOException("测速数据未完整接收")
                        }
                    }
                }
                .awaitAll()
            received.get() * 1e9 / (SystemClock.elapsedRealtimeNanos() - started).coerceAtLeast(1)
        } finally {
            ticker.cancel()
        }
    }

@Composable
internal fun TransferTabs(tab: String, choose: (String) -> Unit) =
    PageTabs(listOf("上传" to "上传", "下载" to "下载", "测速" to "测速"), tab, choose)

@Composable
internal fun NetworkSpeedPanel(cloud: Cloud) {
    val scope = rememberCoroutineScope()
    var single by rememberSaveable(cloud.address) { mutableDoubleStateOf(0.0) }
    var four by rememberSaveable(cloud.address) { mutableDoubleStateOf(0.0) }
    var phase by remember { mutableIntStateOf(0) }
    var received by remember { mutableLongStateOf(0L) }
    var message by remember { mutableStateOf("") }
    var job by remember { mutableStateOf<Job?>(null) }
    Panel {
        SectionTitle("网络测速")
        Text(
            "测量从当前 NAS 下载到手机的速度。每轮 6 MiB，全程约 13 MB 流量。",
            style = MaterialTheme.typography.bodyMedium,
        )
        if (phase != 0) OutlinedButton(onClick = { job?.cancel() }) { Text("取消测速") }
        else
            Button(
                onClick = {
                    single = 0.0
                    four = 0.0
                    message = ""
                    job =
                        scope.launch {
                            try {
                                for (n in listOf(1, 4)) {
                                    phase = n
                                    received = 0
                                    val rate = measureDownload(cloud, n) { received = it }
                                    if (n == 1) single = rate else four = rate
                                }
                                message = "测速完成"
                            } catch (e: SocketTimeoutException) {
                                message = "测速超时，可重新测试"
                            } catch (e: CancellationException) {
                                message = "已取消测速"
                                throw e
                            } catch (e: Exception) {
                                message = e.message ?: "测速失败"
                            } finally {
                                phase = 0
                            }
                        }
                }
            ) {
                Text(if (message.isBlank() && single == 0.0) "开始测速" else "重新测速")
            }
        if (message.isNotEmpty()) Text(message, style = MaterialTheme.typography.bodySmall)
        for (n in listOf(1, 4)) {
            val rate = if (n == 1) single else four
            Surface(
                color = MaterialTheme.colorScheme.surfaceContainer,
                shape = MaterialTheme.shapes.medium,
            ) {
                Column(
                    Modifier.fillMaxWidth().padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Text(if (n == 1) "单连接" else "四并发", style = MaterialTheme.typography.labelLarge)
                    Text(
                        if (rate > 0) String.format(Locale.ROOT, "%.2f Mbps", rate * 8 / 1e6)
                        else "— Mbps",
                        style = MaterialTheme.typography.headlineSmall,
                        color = MaterialTheme.colorScheme.primary,
                    )
                    Text(
                        if (rate > 0) String.format(Locale.ROOT, "%.2f MB/s", rate / 1e6)
                        else if (phase == n)
                            String.format(Locale.ROOT, "%.1f / 6 MiB", received / 1048576.0)
                        else "待测",
                        style = MaterialTheme.typography.bodySmall,
                    )
                    LinearProgressIndicator(
                        progress = {
                            if (rate > 0) 1f
                            else if (phase == n) received.toFloat() / sampleSize else 0f
                        },
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
        }
    }
}
