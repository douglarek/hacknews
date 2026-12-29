package com.github.douglarek.hacknews.modules.installer

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.core.content.FileProvider
import dev.mygo.Native
import java.io.File

fun makeInstaller(): Installer = AndroidInstaller()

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
        if (!file.isFile) {
            throw IllegalArgumentException("APK not found: $path")
        }
        val uri = FileProvider.getUriForFile(c, c.packageName + ".mygo.files", file)
        val intent = Intent(Intent.ACTION_VIEW)
            .setDataAndType(uri, "application/vnd.android.package-archive")
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        intent.clipData = ClipData.newRawUri("", uri)
        c.startActivity(intent)
    }
}
