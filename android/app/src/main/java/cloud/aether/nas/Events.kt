package cloud.aether.nas

import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.callbackFlow
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONObject

fun Cloud.fileChanges() =
    callbackFlow<Unit> {
        val listener =
            object : WebSocketListener() {
                override fun onMessage(webSocket: WebSocket, text: String) {
                    val topic = runCatching { JSONObject(text).optString("topic") }.getOrNull()
                    if (topic == "files" || topic == "storage") trySend(Unit)
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    close(if (response?.code == 401) ApiFailure(401, "登录已过期，请重新登录") else t)
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    close()
                }
            }
        val socket = Cloud.http.newWebSocket(request("events").build(), listener)
        awaitClose { socket.cancel() }
    }
