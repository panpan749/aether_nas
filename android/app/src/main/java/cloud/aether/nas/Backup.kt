package cloud.aether.nas

import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract
import androidx.work.*
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

class PhotoBackup(private val c: Context, params: WorkerParameters) : CoroutineWorker(c, params) {
    override suspend fun doWork(): Result =
        withContext(Dispatchers.IO) {
            val prefs = c.getSharedPreferences("backup", 0)
            val tree =
                prefs.getString("tree", null)?.let(Uri::parse)
                    ?: return@withContext Result.success()
            if (Cloud.from(c).address != prefs.getString("server", ""))
                return@withContext Result.success()
            val root = prefs.getString("root", "data") ?: "data"
            try {
                val drives = Cloud.from(c).obj("overview").getJSONArray("roots").objects()
                if (drives.none { it.text("dataRoot") == root }) return@withContext Result.success()
                val pending = ArrayDeque<String>()
                val visited = HashSet<String>()
                pending.add(DocumentsContract.getTreeDocumentId(tree))
                while (pending.isNotEmpty() && !isStopped) {
                    val parent = pending.removeFirst()
                    if (!visited.add(parent)) continue
                    val query = DocumentsContract.buildChildDocumentsUriUsingTree(tree, parent)
                    c.contentResolver
                        .query(
                            query,
                            arrayOf(
                                DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                                DocumentsContract.Document.COLUMN_MIME_TYPE,
                                DocumentsContract.Document.COLUMN_LAST_MODIFIED,
                                DocumentsContract.Document.COLUMN_SIZE,
                            ),
                            null,
                            null,
                            null,
                        )
                        ?.use { cur ->
                            while (cur.moveToNext()) {
                                val id = cur.getString(0)
                                val type = cur.getString(1)
                                if (type == DocumentsContract.Document.MIME_TYPE_DIR) {
                                    pending.add(id)
                                    continue
                                }
                                if (!type.startsWith("image/")) continue
                                val key =
                                    (if (root == "data") "file:" else "file:" + root + ":") +
                                        tree +
                                        ":" +
                                        id +
                                        ":" +
                                        cur.getLong(2) +
                                        ":" +
                                        cur.getLong(3)
                                if (!prefs.contains(key)) {
                                    val uri = DocumentsContract.buildDocumentUriUsingTree(tree, id)
                                    val job = Jobs.upload(c, uri, root)
                                    prefs.edit().putString(key, job).commit()
                                }
                            }
                        }
                }
                Result.success()
            } catch (e: SecurityException) {
                Result.failure()
            } catch (e: Exception) {
                Result.retry()
            }
        }

    companion object {
        fun configure(c: Context, tree: Uri?, root: String = "") {
            require(tree == null || root.isNotEmpty()) { "请选择备份目标" }
            c.getSharedPreferences("backup", 0)
                .edit()
                .putString("tree", tree?.toString())
                .putString("root", root)
                .putString("server", Cloud.from(c).address)
                .apply()
            val wm = WorkManager.getInstance(c)
            if (tree == null) {
                wm.cancelUniqueWork("photo-backup")
                return
            }
            val work =
                PeriodicWorkRequestBuilder<PhotoBackup>(30, TimeUnit.MINUTES)
                    .setConstraints(
                        Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()
                    )
                    .build()
            wm.enqueueUniquePeriodicWork("photo-backup", ExistingPeriodicWorkPolicy.UPDATE, work)
        }
    }
}
