package cloud.aether.nas

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import org.json.JSONObject

@Composable
internal fun TransferCard(
    j: JSONObject,
    location: String?,
    pause: () -> Unit,
    resume: () -> Unit,
    remove: () -> Unit,
    open: () -> Unit,
) {
    val size = j.optLong("size")
    val done = j.optLong("done")
    val status = j.text("status")
    val speed = j.optLong("speed")
    val download = j.text("direction") == "download"
    val progress by
        animateFloatAsState(
            if (status == "complete") 1f
            else if (size > 0) (done.toFloat() / size).coerceIn(0f, 1f) else 0f,
            label = "bytes",
        )
    val state =
        when (status) {
            "running" ->
                when (j.text("phase")) {
                    "verifying" -> "正在校验文件"
                    "saving" -> "正在保存到手机"
                    else -> if (download && speed == 0L && done < size) "等待服务器数据" else "传输中"
                }
            "queued" -> "等待中"
            "paused" -> "已暂停"
            "failed" -> "失败"
            "complete" -> "已完成"
            else -> status
        }
    Panel {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Glyph(
                if (status == "complete") R.drawable.ic_check else R.drawable.ic_transfer,
                Modifier.size(19.dp),
            )
            Text(
                j.text("name"),
                fontWeight = FontWeight.SemiBold,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        LinearProgressIndicator(progress = { progress }, modifier = Modifier.fillMaxWidth())
        Text(
            state +
                " · " +
                sizeText(done) +
                " / " +
                sizeText(size) +
                (if (status == "running" && speed > 0) " · " + sizeText(speed) + "/s" else ""),
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (location != null)
            Text(
                location,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        if (j.has("error")) Text(j.text("error"), color = MaterialTheme.colorScheme.error)
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            when (status) {
                "running",
                "queued" -> OutlinedButton(onClick = pause) { Text("暂停") }
                "paused",
                "failed" ->
                    OutlinedButton(onClick = resume) {
                        Text(if (status == "paused") "继续" else "重试")
                    }
                "complete" -> if (download) FilledTonalButton(onClick = open) { Text("打开文件") }
            }
            TextButton(onClick = remove) { Text("移除") }
        }
    }
}
