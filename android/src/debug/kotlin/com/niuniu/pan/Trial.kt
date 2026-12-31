package com.niuniu.pan

import android.app.Application
import android.content.Context
import android.content.SharedPreferences
import android.webkit.WebView
import org.json.JSONArray
import org.json.JSONObject
import java.io.DataInputStream
import java.io.FileNotFoundException
import java.net.InetAddress
import java.net.Socket
import java.security.KeyStore
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import kotlin.concurrent.thread

// The trial app (debug build): the app as it is, with everything it talks to in the same process, on localhost. For the
// tests in e2e/, and for a person who tries it on a phone before there is a server. Two drive domains with one service
// behind them, as during a switch; the files come from trial.sh.
private const val OLD = 8441
private const val NEW = 8442
private const val BACKUP = 8443
private const val FIND = 8444
private const val PAY = 8445

class Trial : Application() {
    companion object {
        fun kept(context: Context): SharedPreferences = context.getSharedPreferences("trial", MODE_PRIVATE)
    }

    private val kept by lazy { kept(this) }
    private val on = { name: String -> kept.getBoolean(name, false) }

    override fun onCreate() {
        super.onCreate()
        WebView.setWebContentsDebuggingEnabled(true) // before version 113 a debug build alone was not enough
        // Here and not in the threads: the page is asked for right after this.
        val sockets = (OLD..PAY).associateWith { tls.serverSocketFactory.createServerSocket(it, 50, InetAddress.getByName("127.0.0.1")) }
        for ((port, socket) in sockets) thread {
            while (true) {
                val client = socket.accept()
                // As a blocked domain most often is: no answer, and no error either.
                if (port == OLD && on("old") || port == BACKUP && on("backup")) held += client
                else thread { runCatching { serve(port, client) } }
            }
        }
    }

    private val held = mutableListOf<Socket>()

    private val tls by lazy {
        val keys = KeyStore.getInstance("PKCS12")
        keys.load(assets.open("localhost.p12"), "localhost".toCharArray())
        val managers = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm())
        managers.init(keys, "localhost".toCharArray())
        SSLContext.getInstance("TLS").apply { init(managers.keyManagers, null, null) }
    }

    private class Answer(val body: ByteArray, val type: String, val status: Int = 200, val more: String = "")

    private fun json(value: JSONObject, status: Int = 200, more: String = "") = Answer(value.toString().toByteArray(), "application/json", status, more)
    private fun error(status: Int, code: String) = json(JSONObject().put("error", JSONObject().put("code", code)), status)

    private fun serve(port: Int, client: Socket) {
        client.use {
            val input = DataInputStream(it.inputStream.buffered())
            @Suppress("DEPRECATION") val line = { input.readLine().orEmpty() }
            val (method, target) = line().split(' ')
            val headers = generateSequence { line().ifEmpty { null } }.associate { h -> h.substringBefore(':').lowercase() to h.substringAfter(": ") }
            val body = ByteArray(headers["content-length"]?.toInt() ?: 0)
            input.readFully(body)
            val a = answer(port, method, target.substringBefore('?'), headers["authorization"].orEmpty().removePrefix("Bearer "), String(body))
            it.outputStream.write("HTTP/1.1 ${a.status} .\r\nContent-Type: ${a.type}\r\nContent-Length: ${a.body.size}\r\nConnection: close\r\n${a.more}\r\n".toByteArray() + a.body)
        }
    }

    private val open = "Access-Control-Allow-Origin: *\r\nCache-Control: no-store\r\n"
    private fun list() = asset(if (on("moved")) "list-new" else "list-old")

    private fun answer(port: Int, method: String, path: String, token: String, body: String): Answer = when {
        port == BACKUP -> Answer(list(), "text/plain", more = open)
        path == "/find.mp4" -> file("find.mp4")
        port == FIND -> page("find", path)
        port == PAY -> page("pay", path)
        path.startsWith("/api/v1/") -> api(port, method, path.removePrefix("/api/v1"), token, body)
        else -> page("shell", path)
    }

    private fun asset(name: String) = assets.open(name).use { it.readBytes() }

    private val types = mapOf("html" to "text/html", "js" to "text/javascript", "css" to "text/css", "mp4" to "video/mp4", "m3u8" to "application/vnd.apple.mpegurl")

    private fun file(name: String, more: String = "") = try {
        Answer(asset(name), types[name.substringAfterLast('.')] ?: "application/octet-stream", more = more)
    } catch (e: FileNotFoundException) {
        error(404, "NOT_FOUND")
    }

    // With the headers of the README.
    private fun page(site: String, path: String) = file(
        site + if (path == "/") "/index.html" else path,
        if (site != "shell") "" else "Cache-Control: no-cache\r\nContent-Security-Policy: default-src 'self'; connect-src 'self' https:; " +
            "img-src 'self' blob:; media-src 'self' blob: https:; frame-src https://localhost:$FIND; object-src 'none'; base-uri 'none'; frame-ancestors 'none'\r\n",
    )

    // The drive API of docs/contract.md, for as many accounts as there are. Every one of them is a member with the same folder.
    private fun api(port: Int, method: String, path: String, token: String, body: String): Answer {
        if (path == "/domains") return json(
            JSONObject().put("list", String(list())).put("key", String(asset("key"))).put("find", "https://localhost:$FIND"), more = open,
        )
        if (path.startsWith("/hls/")) return file("film" + path.removePrefix("/hls"))
        if (method == "POST" && path == "/users") {
            val code = (1..16).map { "0123456789ABCDEFGHJKMNPQRSTVWXYZ".random() }.joinToString("")
            val id = (kept.getInt("users", 0) + 1).also { kept.edit().putInt("users", it).putString("code $code", "$it").commit() }
            return json(login("$id").put("recovery_code", code.chunked(4).joinToString("-")), 201)
        }
        if (method == "POST" && path == "/sessions") {
            val code = JSONObject(body).getString("recovery_code").replace("-", "")
            val id = kept.getString("code $code", null) ?: return error(401, "UNAUTHENTICATED")
            return json(login(id))
        }
        val id = token.substringBefore('.')
        if (token.isEmpty() || kept.getString("session $id", null) != token) return error(401, "UNAUTHENTICATED")
        val order = path.removePrefix("/orders/")
        return when ("$method $path") {
            "GET /me" -> json(me(id))
            "GET /saves" -> items(JSONObject().put("folder_id", "1").put("name", "试用视频").put("video_count", 2).put("pinned", false).put("has_update", false).put("seen_at", "2026-01-02T00:00:00Z"))
            "GET /purchases" -> items()
            "GET /saves/1/videos" -> items(video("1", "横的视频"), video("2", "竖的视频"))
            "GET /videos/1/play", "GET /videos/2/play" -> json(
                JSONObject().put("url", "https://localhost:$port/api/v1/hls/${path.split('/')[2]}.m3u8").put("expires_at", "2030-01-01T00:00:00Z"),
            )
            "POST /orders" -> json(JSONObject().put("id", "1").put("pay_url", "https://localhost:$PAY/"), 201)
            "GET /orders/$order" -> json(JSONObject().put("status", if (on("paid")) "paid" else "pending"))
            else -> error(404, "NOT_FOUND")
        }
    }

    private fun items(vararg all: JSONObject) = json(JSONObject().put("items", JSONArray(all.toList())).put("next_cursor", JSONObject.NULL))
    private fun video(id: String, title: String) =
        JSONObject().put("id", id).put("title", title).put("duration_sec", 60).put("cover_url", JSONObject.NULL).put("ready_at", "2026-01-01T00:00:00Z")

    private fun me(id: String) = JSONObject().put("id", id).put("is_member", true).put("member_days_left", if (on("paid")) 210 else 30).put("discover_token", "$id.0")

    private fun login(id: String): JSONObject {
        val token = "$id.${(1..32).map { ('a'..'z').random() }.joinToString("")}"
        kept.edit().putString("session $id", token).commit()
        return JSONObject().put("session_token", token).put("me", me(id))
    }
}
