package com.niuniu.pan

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.SharedPreferences
import android.content.pm.ActivityInfo
import android.net.Uri
import android.os.Bundle
import android.view.View
import android.view.ViewGroup
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import android.widget.Toast

private const val START = "start"
private const val PICK = 1

// The app is the web page of the drive domain (docs/contract.md: 外壳网页). Finding a new domain, the login, the failure
// page: all of it is the page's work, the same as on an iPhone. Here is only what a WebView leaves to its app.
class MainActivity : Activity() {
    private lateinit var web: WebView
    private lateinit var kept: SharedPreferences
    private lateinit var opened: String
    private lateinit var start: String
    private var film: WebChromeClient.CustomViewCallback? = null
    private var picked: ValueCallback<Array<Uri>>? = null

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        kept = getSharedPreferences("kept", MODE_PRIVATE) // the name never changes: the address in it would be lost
        opened = kept.getString(START, null) ?: BuildConfig.DRIVE
        start = if (opened == BuildConfig.DRIVE) opened else "$opened/#apk=${BuildConfig.DRIVE}"
        web = WebView(this)
        web.setBackgroundColor(getColor(R.color.paper)) // or the screen is white until the page is there
        web.settings.javaScriptEnabled = true
        web.settings.domStorageEnabled = true
        web.webViewClient = Pages()
        web.webChromeClient = Chrome()
        setContentView(web)
        web.loadUrl(start)
    }

    // An account lives under the domain it was made on. So once there is one, the domain opened at this start is opened
    // ever after, also by a newer package with another one in it. Without one nothing is kept: a loaded page is no sign,
    // because the WebView's own error page counts as one.
    private fun remember() {
        if (kept.contains(START)) return
        web.evaluateJavascript("localStorage.getItem('recovery_code') !== null") {
            if (it == "true") kept.edit().putString(START, opened).apply()
        }
    }

    // Not onStop: up to Android 11 the back key destroys the page right after that, before it has answered.
    override fun onPause() {
        super.onPause()
        remember()
    }

    // A first start without a network ends on the WebView's own error page, and one behind the login page of a Wi-Fi, with
    // a certificate that is not ours, on no page at all (no url). Nothing there tries again, and from Android 12 on
    // neither the back key nor the icon starts the app anew.
    override fun onRestart() {
        super.onRestart()
        web.evaluateJavascript("location.protocol") {
            if (it != "\"https:\"") {
                if (web.url == null) web.loadUrl(start) else web.reload()
            }
        }
    }

    // Up to Android 10 the system puts its bars back over the film when the app is left for a moment.
    override fun onWindowFocusChanged(focused: Boolean) {
        super.onWindowFocusChanged(focused)
        if (focused && film != null) hideBars()
    }

    private fun hideBars() {
        window.decorView.systemUiVisibility =
            View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY or View.SYSTEM_UI_FLAG_FULLSCREEN or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
    }

    override fun onDestroy() {
        super.onDestroy()
        web.destroy()
    }

    @Deprecated("The way that works on every Android from 8 on")
    override fun onBackPressed() {
        val film = film
        if (film != null) film.onCustomViewHidden()
        else if (web.canGoBack()) web.goBack()
        else super.onBackPressed()
    }

    @Deprecated("The replacement is a library")
    override fun onActivityResult(request: Int, result: Int, data: Intent?) {
        picked?.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(result, data))
        picked = null
    }

    private inner class Pages : WebViewClient() {
        override fun onPageFinished(view: WebView, url: String) = remember()

        // Other sites stay in here: the drive's next domain, and the page of the payment company, whose way back leads
        // to ours. Paying itself happens in WeChat or Alipay. No other app is anybody's business, and no app at all is
        // that of a frame: ours holds the discover page.
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
            val url = request.url
            if (url.scheme == "https") return false
            if (request.isForMainFrame && (url.scheme == "weixin" || url.scheme == "alipays")) {
                try {
                    startActivity(Intent(Intent.ACTION_VIEW, url))
                } catch (e: ActivityNotFoundException) {
                    Toast.makeText(this@MainActivity, "没有安装${if (url.scheme == "weixin") "微信" else "支付宝"}", Toast.LENGTH_LONG).show()
                }
            }
            return true
        }
    }

    private inner class Chrome : WebChromeClient() {
        private var screen: View? = null
        private var bars = 0 // dark letters on a light ground, set by the theme

        override fun onShowCustomView(view: View, callback: CustomViewCallback) {
            film = callback
            screen = view
            addContentView(view, FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT))
            bars = window.decorView.systemUiVisibility
            hideBars()
            // The page asks for this by itself (Player.vue), but a WebView refuses. A film that stands stays upright.
            web.evaluateJavascript("(v => v.videoWidth > v.videoHeight)(document.querySelector('video'))") {
                if (it == "true" && film != null) requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
            }
        }

        override fun onHideCustomView() {
            (screen!!.parent as ViewGroup).removeView(screen)
            screen = null
            film = null
            window.decorView.systemUiVisibility = bars
            requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        }

        override fun onShowFileChooser(view: WebView, result: ValueCallback<Array<Uri>>, params: FileChooserParams): Boolean {
            picked = result
            startActivityForResult(params.createIntent(), PICK)
            return true
        }
    }
}
