package com.csuit.shell

import android.content.Context
import android.util.Base64
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.math.BigInteger
import java.net.HttpURLConnection
import java.net.URL
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.SecureRandom
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.ECPoint
import java.security.spec.ECPublicKeySpec
import java.security.spec.PKCS8EncodedKeySpec
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

object OwnPush {
    const val GONE = -1
    const val BUSY = -2
    const val FAILED = -3
    private const val PREFS = "shell_ownpush"
    private val gate = Mutex()
    private const val B64 = Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP

    fun registered(context: Context): Boolean =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString("id", null) != null

    fun baseUrl(context: Context): String? {
        val subdomain = InstanceStore(context).subdomain() ?: return null
        return Shell.config.baseUrl(subdomain)
    }

    fun ensureKeys(context: Context): JSONObject {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        if (prefs.getString("priv", null) == null || prefs.getString("pub", null) == null || prefs.getString("auth", null) == null) {
            val generator = KeyPairGenerator.getInstance("EC")
            generator.initialize(ECGenParameterSpec("secp256r1"))
            val pair = generator.generateKeyPair()
            val auth = ByteArray(16)
            SecureRandom().nextBytes(auth)
            prefs.edit()
                .putString("priv", Base64.encodeToString(pair.private.encoded, B64))
                .putString("pub", Base64.encodeToString(uncompressed(pair.public as ECPublicKey), B64))
                .putString("auth", Base64.encodeToString(auth, B64))
                .apply()
        }
        return JSONObject()
            .put("p256dh", prefs.getString("pub", ""))
            .put("auth", prefs.getString("auth", ""))
    }

    fun readMessage(context: Context, body: ByteArray): String {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        return String(decrypt(prefs, body), Charsets.UTF_8)
    }

    suspend fun register(context: Context, baseUrl: String): JSONObject = withContext(Dispatchers.IO) {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        ensureKeys(context)
        if (prefs.getString("id", null) == null || prefs.getString("base", null) != baseUrl) {
            val created = request(baseUrl, "POST", "/push/gw/devices", null, null, 15)
            if (created.first != 201) throw PhoneException("gateway_unavailable")
            val body = JSONObject(created.second)
            prefs.edit()
                .putString("id", body.getString("id"))
                .putString("token", body.getString("token"))
                .putString("endpoint", body.getString("endpoint"))
                .putString("base", baseUrl)
                .putLong("ack", 0L)
                .apply()
        }
        JSONObject()
            .put("endpoint", prefs.getString("endpoint", ""))
            .put("p256dh", prefs.getString("pub", ""))
            .put("auth", prefs.getString("auth", ""))
    }

    fun schedule(context: Context) {
        PollAlarm.schedule(context)
    }

    fun clear(context: Context) {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val id = prefs.getString("id", null)
        val token = prefs.getString("token", null)
        val base = prefs.getString("base", null)
        prefs.edit().clear().apply()
        PushState.onUnregistered(context)
        PollAlarm.cancel(context)
        NotificationsMode.stop(context)
        if (id != null && token != null && base != null) {
            Thread {
                try {
                    request(base, "DELETE", "/push/gw/devices", id, token, 15)
                } catch (e: Exception) {
                    android.util.Log.w("Shell", "could not remove the push device from the server", e)
                }
            }.start()
        }
    }

    /** Messages shown, or [GONE], [BUSY] or [FAILED]. */
    suspend fun pull(context: Context, waitSeconds: Int): Int = withContext(Dispatchers.IO) {
        if (!gate.tryLock()) return@withContext BUSY
        try {
            pullLocked(context, waitSeconds)
        } finally {
            gate.unlock()
        }
    }

    private fun pullLocked(context: Context, waitSeconds: Int): Int {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val id = prefs.getString("id", null)
        val token = prefs.getString("token", null)
        val base = prefs.getString("base", null)
        if (id == null || token == null || base == null) return GONE
        val ack = prefs.getLong("ack", 0L)
        val result = try {
            request(base, "GET", "/push/gw/pull?ack=$ack&wait=$waitSeconds", id, token, if (waitSeconds == 0) 8 else waitSeconds + 15)
        } catch (e: Exception) {
            android.util.Log.w("Shell", "push poll failed", e)
            return FAILED
        }
        if (result.first == 401) {
            android.util.Log.w("Shell", "push gateway no longer knows this device, registration cleared")
            prefs.edit().clear().apply()
            PushState.onUnregistered(context)
            return GONE
        }
        if (result.first != 200) {
            android.util.Log.w("Shell", "push poll returned HTTP ${result.first}")
            return FAILED
        }
        var shown = 0
        val messages = JSONObject(result.second).getJSONArray("messages")
        for (i in 0 until messages.length()) {
            val item = messages.getJSONObject(i)
            val seq = item.getLong("seq")
            try {
                val plain = decrypt(prefs, Base64.decode(item.getString("body"), B64))
                Notifier.show(context, String(plain, Charsets.UTF_8))
                shown++
            } catch (e: Exception) {
                android.util.Log.e("Shell", "push message seq=$seq could not be read", e)
            }
            prefs.edit().putLong("ack", seq).apply()
        }
        return shown
    }

    private fun request(base: String, method: String, path: String, id: String?, token: String?, timeoutSeconds: Int): Pair<Int, String> {
        val conn = URL(base + path).openConnection() as HttpURLConnection
        try {
            conn.requestMethod = method
            conn.connectTimeout = minOf(15, timeoutSeconds) * 1000
            conn.readTimeout = timeoutSeconds * 1000
            conn.instanceFollowRedirects = false
            if (id != null) conn.setRequestProperty("X-Device-Id", id)
            if (token != null) conn.setRequestProperty("Authorization", "Bearer $token")
            if (method == "POST") {
                conn.doOutput = true
                conn.setFixedLengthStreamingMode(0)
                conn.outputStream.close()
            }
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val text = stream?.bufferedReader()?.use { it.readText() } ?: ""
            return Pair(code, text)
        } finally {
            conn.disconnect()
        }
    }

    private fun uncompressed(key: ECPublicKey): ByteArray {
        val out = ByteArray(65)
        out[0] = 4
        fixed(key.w.affineX).copyInto(out, 1)
        fixed(key.w.affineY).copyInto(out, 33)
        return out
    }

    private fun fixed(value: BigInteger): ByteArray {
        val raw = value.toByteArray()
        val out = ByteArray(32)
        if (raw.size >= 32) {
            raw.copyInto(out, 0, raw.size - 32, raw.size)
        } else {
            raw.copyInto(out, 32 - raw.size)
        }
        return out
    }

    private fun hmac(key: ByteArray, data: ByteArray): ByteArray {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(key, "HmacSHA256"))
        return mac.doFinal(data)
    }

    private fun expand(prk: ByteArray, info: ByteArray, length: Int): ByteArray =
        hmac(prk, info + byteArrayOf(1)).copyOf(length)

    private fun decrypt(prefs: android.content.SharedPreferences, body: ByteArray): ByteArray {
        if (body.size < 21 + 16) throw IllegalArgumentException("message too short")
        val salt = body.copyOfRange(0, 16)
        val idLen = body[20].toInt() and 0xFF
        if (idLen != 65 || body.size < 21 + idLen + 17) throw IllegalArgumentException("unexpected sender key")
        val senderRaw = body.copyOfRange(21, 21 + idLen)
        val cipherText = body.copyOfRange(21 + idLen, body.size)

        val own = KeyFactory.getInstance("EC")
        val priv = own.generatePrivate(PKCS8EncodedKeySpec(Base64.decode(prefs.getString("priv", ""), B64)))
        val uaPub = Base64.decode(prefs.getString("pub", ""), B64)
        val authSecret = Base64.decode(prefs.getString("auth", ""), B64)

        val generator = KeyPairGenerator.getInstance("EC")
        generator.initialize(ECGenParameterSpec("secp256r1"))
        val params = (generator.generateKeyPair().public as ECPublicKey).params
        val point = ECPoint(BigInteger(1, senderRaw.copyOfRange(1, 33)), BigInteger(1, senderRaw.copyOfRange(33, 65)))
        val senderKey = own.generatePublic(ECPublicKeySpec(point, params))

        val agreement = KeyAgreement.getInstance("ECDH")
        agreement.init(priv)
        agreement.doPhase(senderKey, true)
        val shared = agreement.generateSecret()

        val prkKey = hmac(authSecret, shared)
        val keyInfo = "WebPush: info\u0000".toByteArray(Charsets.US_ASCII) + uaPub + senderRaw
        val ikm = expand(prkKey, keyInfo, 32)
        val prk = hmac(salt, ikm)
        val cek = expand(prk, "Content-Encoding: aes128gcm\u0000".toByteArray(Charsets.US_ASCII), 16)
        val nonce = expand(prk, "Content-Encoding: nonce\u0000".toByteArray(Charsets.US_ASCII), 12)

        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, SecretKeySpec(cek, "AES"), GCMParameterSpec(128, nonce))
        val padded = cipher.doFinal(cipherText)
        var end = padded.size
        while (end > 0 && padded[end - 1].toInt() == 0) end--
        if (end == 0 || padded[end - 1].toInt() != 2) throw IllegalArgumentException("bad padding delimiter")
        return padded.copyOfRange(0, end - 1)
    }
}
