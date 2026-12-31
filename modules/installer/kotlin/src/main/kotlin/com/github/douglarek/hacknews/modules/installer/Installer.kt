package com.github.douglarek.hacknews.modules.installer

import android.app.PendingIntent
import android.content.ActivityNotFoundException
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.os.Build
import android.provider.Settings
import dev.mygo.Native
import java.io.File
import java.io.FileInputStream

fun makeInstaller(): Installer = AndroidInstaller()

// InstallStatus carries the Go callback from the broadcast receiver back to
// the active Installer subscription. The receiver is created by Android, so
// it cannot hold the Installer instance directly.
private object InstallStatus {
    @Volatile
    var listener: ((Boolean, String) -> kotlin.Unit)? = null

    fun emit(ok: Boolean, message: String) {
        listener?.invoke(ok, message)
    }
}

private class AndroidInstaller : Installer {
    override fun canInstall(): Boolean {
        return Native.context.packageManager.canRequestPackageInstalls()
    }

    override fun openInstallSettings() {
        val c = Native.context
        val packageUri = Uri.parse("package:" + c.packageName)
        val intent = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, packageUri)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        try {
            c.startActivity(intent)
        } catch (_: ActivityNotFoundException) {
            c.startActivity(
                Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, packageUri)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            )
        }
    }

    override fun install(path: String) {
        val c = Native.context
        if (!c.packageManager.canRequestPackageInstalls()) {
            throw SecurityException("install permission not granted")
        }
        val file = File(path)
        if (!file.isFile || file.length() <= 0) {
            throw IllegalArgumentException("APK not found: $path")
        }
        val installer = c.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_REQUIRED)
        }
        val sessionId = installer.createSession(params)
        try {
            installer.openSession(sessionId).use { session ->
                FileInputStream(file).use { input ->
                    session.openWrite("hacknews-update.apk", 0, file.length()).use { out ->
                        input.copyTo(out)
                        session.fsync(out)
                    }
                }
                val intent = Intent(c, InstallStatusReceiver::class.java).apply {
                    action = "com.github.douglarek.hacknews.INSTALL_STATUS"
                    putExtra("apk_path", path)
                }
                val flags = PendingIntent.FLAG_UPDATE_CURRENT or if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                    PendingIntent.FLAG_MUTABLE
                } else {
                    0
                }
                val pending = PendingIntent.getBroadcast(c, sessionId, intent, flags)
                session.commit(pending.intentSender)
            }
        } catch (e: Exception) {
            runCatching { installer.abandonSession(sessionId) }
            throw e
        }
    }

    override fun onInstallStatus(f: (Boolean, String) -> kotlin.Unit): AutoCloseable {
        InstallStatus.listener = f
        return AutoCloseable {
            if (InstallStatus.listener === f) {
                InstallStatus.listener = null
            }
        }
    }
}

/**
 * Receives PackageInstaller session callbacks. Android delivers
 * STATUS_PENDING_USER_ACTION with the system confirmation Intent in
 * EXTRA_INTENT; starting it shows the update confirmation dialog. A final
 * result goes back to Go through the Installer subscription.
 */
class InstallStatusReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        when (status) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                val confirm = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java)
                } else {
                    @Suppress("DEPRECATION")
                    intent.getParcelableExtra(Intent.EXTRA_INTENT)
                }
                if (confirm != null) {
                    runCatching {
                        context.startActivity(confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                    }.onFailure { e ->
                        InstallStatus.emit(false, e.message ?: "OpenInstallerFailed")
                    }
                } else {
                    InstallStatus.emit(false, "NoConfirmIntent")
                }
            }
            PackageInstaller.STATUS_SUCCESS -> {
                val apkPath = intent.getStringExtra("apk_path")
                if (!apkPath.isNullOrEmpty()) {
                    runCatching { File(apkPath).delete() }
                }
                InstallStatus.emit(true, "")
            }
            else -> {
                val message = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE) ?: "code $status"
                InstallStatus.emit(false, message)
            }
        }
    }
}
