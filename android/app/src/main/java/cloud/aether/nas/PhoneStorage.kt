package cloud.aether.nas

import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.core.content.FileProvider
import java.io.File
import java.io.IOException

internal object PhoneDownloads {
    val location: String
        get() = if (Build.VERSION.SDK_INT >= 29) "下载 / Aether" else "应用专属下载 / Aether"

    fun create(c: Context, name: String, mime: String): Uri {
        val clean =
            name.replace(Regex("""[\\/\p{Cntrl}]"""), "_").trim().trim('.').ifEmpty { "download" }
        if (Build.VERSION.SDK_INT >= 29) {
            val values =
                ContentValues().apply {
                    put(MediaStore.MediaColumns.DISPLAY_NAME, clean)
                    put(
                        MediaStore.MediaColumns.MIME_TYPE,
                        mime.ifBlank { "application/octet-stream" },
                    )
                    put(
                        MediaStore.MediaColumns.RELATIVE_PATH,
                        Environment.DIRECTORY_DOWNLOADS + "/Aether/",
                    )
                    put(MediaStore.MediaColumns.IS_PENDING, 1)
                }
            return c.contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                ?: throw IOException("无法在系统下载中创建文件")
        }
        val base =
            c.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: File(c.filesDir, "Download")
        val folder = File(base, "Aether").apply { mkdirs() }
        val original = File(clean)
        var file = File(folder, clean)
        var i = 1
        while (!file.createNewFile()) {
            val ext = original.extension.let { if (it.isEmpty()) "" else ".$it" }
            file = File(folder, "${original.nameWithoutExtension} (${i++})$ext")
        }
        return FileProvider.getUriForFile(c, c.packageName + ".files", file)
    }

    // null if a pending entry was removed by the OS, true if it was already published.
    fun published(c: Context, uri: Uri): Boolean? {
        if (Build.VERSION.SDK_INT < 29) {
            return try {
                c.contentResolver.openFileDescriptor(uri, "r")?.use { false }
            } catch (_: java.io.FileNotFoundException) {
                null
            }
        }
        return c.contentResolver
            .query(uri, arrayOf(MediaStore.MediaColumns.IS_PENDING), null, null, null)
            ?.use { if (it.moveToFirst()) it.getInt(0) == 0 else null }
    }

    fun publish(c: Context, uri: Uri) {
        if (Build.VERSION.SDK_INT >= 29) {
            val values = ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }
            if (c.contentResolver.update(uri, values, null, null) == 0)
                throw IOException("无法完成下载保存")
        }
    }
}
