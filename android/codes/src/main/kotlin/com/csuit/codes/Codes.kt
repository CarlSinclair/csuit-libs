package com.csuit.codes

import android.graphics.BitmapFactory
import android.net.Uri
import android.util.Log
import com.csuit.shell.PageHost
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.NotFoundException
import com.google.zxing.RGBLuminanceSource
import com.google.zxing.ReaderException
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import com.journeyapps.barcodescanner.ScanIntentResult
import com.journeyapps.barcodescanner.ScanOptions
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.IOException

/** Reads QR codes with the camera or out of a picture. Only products that scan need this library. */
object Codes {
    private const val TAG = "ShellCodes"

    /** Scans with the camera; [refused] is said when it may not be used. */
    fun camera(host: PageHost, refused: String, done: (String) -> Unit) {
        host.activity.askPermission(android.Manifest.permission.CAMERA) { ok ->
            if (!ok) {
                Log.w(TAG, "the camera may not be used")
                host.notice("error", refused)
                return@askPermission
            }
            val ask = ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE).setBeepEnabled(false).setPrompt("").setOrientationLocked(false)
            host.activity.ask(ask.createScanIntent(host.activity)) { result, intent ->
                ScanIntentResult.parseActivityResult(result, intent).contents?.takeIf { it.isNotBlank() }?.let { done(it.trim()) }
            }
        }
    }

    /** Lets a picture be chosen and reads it; [unreadable] is said when there is no code in it. */
    fun picture(host: PageHost, unreadable: String, done: (String) -> Unit) {
        host.activity.pickFiles("image/*", false) { got ->
            val uri = got.firstOrNull() ?: return@pickFiles
            host.work {
                val code = read(host, uri)
                if (code.isNullOrBlank()) host.notice("error", unreadable) else done(code.trim())
            }
        }
    }

    private suspend fun read(host: PageHost, uri: Uri): String? = withContext(Dispatchers.Default) {
        try {
            val open = { host.activity.contentResolver.openInputStream(uri) ?: throw IOException("no content") }
            val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            open().use { BitmapFactory.decodeStream(it, null, o) }
            var step = 1
            while (maxOf(o.outWidth, o.outHeight) / step > 1600) step *= 2
            val b = open().use { BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = step }) } ?: throw IOException("not a picture")
            val dots = IntArray(b.width * b.height)
            b.getPixels(dots, 0, b.width, 0, 0, b.width, b.height)
            QRCodeReader().decode(BinaryBitmap(HybridBinarizer(RGBLuminanceSource(b.width, b.height, dots))), mapOf(DecodeHintType.TRY_HARDER to true)).text
        } catch (e: NotFoundException) {
            Log.i(TAG, "no code in the picture")
            null
        } catch (e: ReaderException) {
            Log.w(TAG, "the code in the picture cannot be read", e)
            null
        } catch (e: IOException) {
            Log.e(TAG, "the picture cannot be opened", e)
            null
        }
    }
}
