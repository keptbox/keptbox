// KeptBox's one change to this plugin: see mobile/third_party/video_player_android/KEPTBOX.md.

package io.flutter.plugins.videoplayer;

import android.content.Context;
import androidx.annotation.NonNull;
import androidx.media3.common.MimeTypes;
import androidx.media3.exoplayer.DefaultRenderersFactory;
import androidx.media3.exoplayer.RenderersFactory;
import androidx.media3.exoplayer.mediacodec.MediaCodecInfo;
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector;
import java.util.ArrayList;
import java.util.List;
import java.util.function.Function;

/**
 * Which decoder plays a film. For AV1 the ones behind Android's old OMX interface go last: on a
 * MediaTek phone with Android 11 {@code OMX.MTK.VIDEO.DECODER.AV1} takes the film, fails its
 * set-up and shows nothing while the sound plays, and Android's own {@code c2.android.av1.decoder}
 * plays it (K539, K724). Newer phones' hardware AV1 decoders use the Codec2 interface ({@code c2.})
 * and stay first; other formats are left as Android orders them.
 */
public final class KeptCodecs {
  private KeptCodecs() {}

  public static final MediaCodecSelector SELECTOR =
      (mimeType, requiresSecureDecoder, requiresTunnelingDecoder) -> {
        List<MediaCodecInfo> all =
            MediaCodecSelector.DEFAULT.getDecoderInfos(
                mimeType, requiresSecureDecoder, requiresTunnelingDecoder);
        return MimeTypes.VIDEO_AV1.equals(mimeType) ? omxLast(all, info -> info.name) : all;
      };

  /** The renderers ExoPlayer would make anyway, with the selector above. */
  @NonNull
  public static RenderersFactory renderers(@NonNull Context context) {
    return new DefaultRenderersFactory(context)
        .setMediaCodecSelector(SELECTOR)
        .setEnableDecoderFallback(true);
  }

  /** The same list with the OMX ones moved to its end, each side in the order it had. */
  @NonNull
  public static <T> List<T> omxLast(@NonNull List<T> all, @NonNull Function<T, String> name) {
    List<T> first = new ArrayList<>(), last = new ArrayList<>();
    for (T item : all) {
      (name.apply(item).startsWith("OMX.") ? last : first).add(item);
    }
    first.addAll(last);
    return first;
  }
}
