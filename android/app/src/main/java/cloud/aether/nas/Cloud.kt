package cloud.aether.nas

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.net.URI
import java.security.KeyStore
import java.util.concurrent.TimeUnit
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import okhttp3.Cookie
import okhttp3.Headers.Companion.toHeaders
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.json.JSONArray
import org.json.JSONObject

class Cloud
private constructor(val address: String, val username: String, private val session: String) {
    val signedIn
        get() = session.isNotEmpty()

    companion object {
        val http =
            OkHttpClient.Builder()
                .connectTimeout(15, TimeUnit.SECONDS)
                .readTimeout(120, TimeUnit.SECONDS)
                .writeTimeout(120, TimeUnit.SECONDS)
                .followRedirects(false)
                .followSslRedirects(false)
                .build()
        private val json = "application/json".toMediaType()

        @Synchronized
        fun from(context: Context): Cloud {
            val prefs = context.getSharedPreferences("connection", 0)
            if (prefs.contains("token")) prefs.edit().remove("token").apply()
            return Cloud(
                prefs.getString("address", "").orEmpty(),
                prefs.getString("username", "").orEmpty(),
                runCatching { Vault.read(prefs.getString("session", null)) }.getOrDefault(""),
            )
        }

        fun connect(context: Context, address: String, username: String, password: String): Cloud {
            val uri = URI(address.trim().trimEnd('/'))
            require(
                uri.scheme in listOf("http", "https") &&
                    uri.host != null &&
                    uri.userInfo == null &&
                    uri.query == null &&
                    uri.fragment == null
            ) {
                "请输入服务端 HTTP 或 HTTPS 地址"
            }
            val target = Cloud(uri.toString(), username.trim(), "")
            return target.authenticate(
                context,
                "auth",
                "POST",
                JSONObject().put("username", target.username).put("password", password),
            )
        }
    }

    private fun authenticate(c: Context, route: String, method: String, data: JSONObject): Cloud {
        val req = request(route).method(method, data.toString().toRequestBody(json)).build()
        return http.newCall(req).execute().use { response ->
            val user = JSONObject(response.checkedText()).getString("username")
            val cookie =
                Cookie.parseAll(req.url, response.headers).firstOrNull {
                    it.name == "aether_session" && it.value.isNotEmpty()
                } ?: throw java.io.IOException("服务端没有返回登录会话")
            val next = Cloud(address, user, cookie.value)
            synchronized(Companion) {
                c.getSharedPreferences("connection", 0)
                    .edit()
                    .putString("address", address)
                    .putString("username", user)
                    .putString("session", Vault.seal(cookie.value))
                    .remove("token")
                    .commit()
            }
            next
        }
    }

    fun changePassword(c: Context, current: String, next: String) =
        authenticate(
            c,
            "account/password",
            "PUT",
            JSONObject().put("currentPassword", current).put("newPassword", next),
        )

    fun forgetSession(c: Context): Cloud =
        synchronized(Companion) {
            val latest = from(c)
            if (address != latest.address || session != latest.session) return@synchronized latest
            c.getSharedPreferences("connection", 0).edit().remove("session").commit()
            Cloud(address, username, "")
        }

    fun logout(c: Context): Cloud {
        try {
            raw("auth", "DELETE")
        } catch (e: ApiFailure) {
            if (e.status != 401) throw e
        }
        return forgetSession(c)
    }

    fun url(route: String) = "$address/api/v1/$route"

    fun headers(): Map<String, String> =
        if (signedIn) mapOf("Cookie" to "aether_session=$session") else emptyMap()

    fun request(route: String): Request.Builder =
        Request.Builder().url(url(route)).headers(headers().toHeaders())

    private fun Response.checkedText(): String {
        val text = body?.string().orEmpty()
        if (!isSuccessful)
            throw ApiFailure(
                code,
                runCatching { JSONObject(text).getString("error") }.getOrDefault("HTTP $code"),
            )
        return text
    }

    fun raw(route: String, method: String = "GET", body: JSONObject? = null): String {
        val payload =
            if (method == "GET" || method == "DELETE") null
            else (body ?: JSONObject()).toString().toRequestBody(json)
        return http.newCall(request(route).method(method, payload).build()).execute().use {
            it.checkedText()
        }
    }

    fun obj(route: String, method: String = "GET", body: JSONObject? = null) =
        JSONObject(raw(route, method, body))
}

fun isArchive(root: String) = root == "data" || root.startsWith("data-")

class ApiFailure(val status: Int, message: String) : java.io.IOException(message)

object Vault {
    private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        return (ks.getKey("aether-session-key", null) as? SecretKey)
            ?: KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
                init(
                    KeyGenParameterSpec.Builder(
                            "aether-session-key",
                            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
                        )
                        .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                        .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                        .build()
                )
                generateKey()
            }
    }

    private fun enc(b: ByteArray) = Base64.encodeToString(b, Base64.NO_WRAP)

    fun seal(value: String): String {
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.ENCRYPT_MODE, key())
        return enc(c.iv) + "." + enc(c.doFinal(value.toByteArray()))
    }

    fun read(value: String?): String {
        if (value == null) return ""
        val parts = value.split('.')
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, Base64.decode(parts[0], 0)))
        return String(c.doFinal(Base64.decode(parts[1], 0)))
    }
}

fun JSONArray.objects() = List(length()) { getJSONObject(it) }

fun JSONObject.text(k: String) = optString(k, "")

fun sizeText(bytes: Long): String =
    android.text.format.Formatter.formatShortFileSize(AppContext.instance, bytes)

object AppContext {
    lateinit var instance: Context
}
