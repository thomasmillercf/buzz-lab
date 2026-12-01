package uk.buzzlab

import android.app.AlertDialog
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.provider.Settings
import android.widget.Toast
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest
import kotlin.concurrent.thread

// Updates from the app's own server, at fixed addresses (backend/update.go): /app/latest.json says
// which build is there, /app/latest.apk is that build. The app fetches both with its own key, so a
// phone joined by invite updates without any sign-in, checks the file's SHA-256, and hands it to
// Android's installer, which asks the person to confirm. Same signing key, so drives are kept.

private const val DAY = 86_400_000L

private fun MainActivity.installedCode(): Long = runCatching { packageManager.getPackageInfo(packageName, 0).longVersionCode }.getOrDefault(0L)

/** Once a day at most, on opening the app: says so only when there's something newer. */
fun MainActivity.maybeCheckUpdate() {
    if (!SyncJob.ready(this) || System.currentTimeMillis() - ui.getLong("updChecked", 0) < DAY) return
    checkUpdate(true)
}

/** Asks the server for its newest build. quiet says nothing unless there's an update. */
fun MainActivity.checkUpdate(quiet: Boolean) {
    if (!SyncJob.ready(this)) {
        if (!quiet) toast("Updates come from your server. Connect to one first.", true)
        return
    }
    if (!quiet) toast("Checking…")
    api("GET", "/app/latest.json", null) { code, body ->
        if (code != 200) {
            if (!quiet) toast(if (code == 404) "The server has no app build to offer." else problem(code, body), true)
            return@api
        }
        ui.edit().putLong("updChecked", System.currentTimeMillis()).apply()
        val o = runCatching { JSONObject(body) }.getOrDefault(JSONObject())
        val newer = o.optLong("versionCode") > installedCode()
        if (!newer) {
            if (!quiet) toast("Buzz Lab ${version()} is the newest.")
            return@api
        }
        AlertDialog.Builder(this)
            .setTitle("Update to ${o.optString("versionName")}?")
            .setMessage("A newer Buzz Lab is on the server. You have ${version()}. Your drives and settings are kept.")
            .setPositiveButton("Update") { _, _ -> update(o.optString("url", "/app/latest.apk"), o.optString("sha256")) }
            .setNegativeButton("Not now", null)
            .show()
    }
}

private fun MainActivity.update(path: String, sha256: String) {
    if (RecService.live != null) {
        toast("A drive is recording. Update after it's saved.", true)
        return
    }
    if (!packageManager.canRequestPackageInstalls()) {
        // Android asks once whether this app may install updates; the switch is on that settings page
        AlertDialog.Builder(this)
            .setMessage("Android needs your OK for Buzz Lab to install its own updates. Turn on \"Allow from this source\", come back, and tap Update again.")
            .setPositiveButton("Open settings") { _, _ ->
                runCatching { startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:$packageName"))) }
            }
            .setNegativeButton("Cancel", null)
            .show()
        return
    }
    toast("Downloading the update…")
    val base = url()
    val auth = SyncJob.auth(ui)
    thread {
        val f = File(cacheDir, "update.apk")
        try {
            val h = URL(base + path).openConnection() as HttpURLConnection
            h.connectTimeout = 15000
            h.readTimeout = 120000
            h.instanceFollowRedirects = false
            h.setRequestProperty("Authorization", auth)
            if (h.responseCode != 200) throw IOException("server said ${h.responseCode}")
            val md = MessageDigest.getInstance("SHA-256")
            h.inputStream.use { i ->
                f.outputStream().use { o ->
                    val buf = ByteArray(65536)
                    while (true) {
                        val n = i.read(buf)
                        if (n < 0) break
                        md.update(buf, 0, n)
                        o.write(buf, 0, n)
                    }
                }
            }
            h.disconnect()
            val got = md.digest().joinToString("") { "%02x".format(it) }
            if (!got.equals(sha256, true)) throw IOException("the download was damaged, try again")
            install(f)
        } catch (x: Exception) {
            f.delete()
            runOnUiThread { toast("Update didn't work: ${SyncJob.why(x)}", true) }
        }
    }
}

/** Hands the file to Android's installer. UpdateResult shows its confirmation screen. */
private fun MainActivity.install(f: File) {
    val pi = packageManager.packageInstaller
    val p = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
    p.setAppPackageName(packageName)
    val id = pi.createSession(p)
    pi.openSession(id).use { s ->
        s.openWrite("buzzlab.apk", 0, f.length()).use { o ->
            f.inputStream().use { it.copyTo(o) }
            s.fsync(o)
        }
        val done = PendingIntent.getBroadcast(
            this,
            id,
            Intent(this, UpdateResult::class.java),
            PendingIntent.FLAG_MUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        s.commit(done.intentSender)
    }
    f.delete()
}

/** What the installer says: show its confirmation screen, or why it didn't install. */
class UpdateResult : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        when (i.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                @Suppress("DEPRECATION")
                val ask = i.getParcelableExtra<Intent>(Intent.EXTRA_INTENT) ?: return
                c.startActivity(ask.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
            PackageInstaller.STATUS_SUCCESS -> {}
            else -> {
                val why = i.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE).orEmpty()
                Toast.makeText(c, "Update didn't install. $why", Toast.LENGTH_LONG).show()
            }
        }
    }
}
