package com.csuit.shell

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.SurfaceTexture
import android.media.MediaPlayer
import android.net.Uri
import android.util.Log
import android.view.Surface as Screen
import android.view.TextureView
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.ImageView
import java.io.IOException

/** A short video that plays in its place, over and over and without sound, for as long as it is on the screen. */
@SuppressLint("ViewConstructor")
class Clip(context: Context, private val host: PageHost, private val src: String, poster: String) : FrameLayout(context), TextureView.SurfaceTextureListener {
    private val picture = TextureView(context)
    private val cover = ImageView(context)
    private var player: MediaPlayer? = null
    private var ratio = 2f / 3f

    init {
        val full = LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT)
        picture.surfaceTextureListener = this
        addView(picture, full)
        cover.scaleType = ImageView.ScaleType.CENTER_CROP
        if (poster.isNotEmpty()) host.images.into(cover, poster, host.look.dp(360))
        addView(cover, full)
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
        layoutParams = android.widget.LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
    }

    override fun onMeasure(widthSpec: Int, heightSpec: Int) {
        val wide = MeasureSpec.getSize(widthSpec)
        super.onMeasure(MeasureSpec.makeMeasureSpec(wide, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec((wide * ratio).toInt(), MeasureSpec.EXACTLY))
    }

    override fun onSurfaceTextureAvailable(texture: SurfaceTexture, width: Int, height: Int) {
        val p = MediaPlayer()
        player = p
        try {
            p.setDataSource(context, Uri.parse(host.absolute(src)))
            p.setSurface(Screen(texture))
            p.setVolume(0f, 0f)
            p.isLooping = true
            p.setOnVideoSizeChangedListener { _, w, h ->
                if (w > 0 && h > 0 && h.toFloat() / w != ratio) {
                    ratio = h.toFloat() / w
                    requestLayout()
                }
            }
            p.setOnInfoListener { _, what, _ ->
                if (what == MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START) cover.visibility = View.GONE
                false
            }
            p.setOnPreparedListener { it.start() }
            p.setOnErrorListener { _, what, extra ->
                Log.w(TAG, "a video could not be played what=$what extra=$extra src=${src.substringBefore('?')}")
                cover.visibility = View.VISIBLE
                true
            }
            p.prepareAsync()
        } catch (e: IOException) {
            Log.w(TAG, "a video could not be opened src=${src.substringBefore('?')}", e)
        }
    }

    override fun onSurfaceTextureSizeChanged(texture: SurfaceTexture, width: Int, height: Int) = Unit

    override fun onSurfaceTextureUpdated(texture: SurfaceTexture) = Unit

    override fun onSurfaceTextureDestroyed(texture: SurfaceTexture): Boolean {
        player?.release()
        player = null
        cover.visibility = View.VISIBLE
        return true
    }

    private companion object {
        const val TAG = "ShellClip"
    }
}
