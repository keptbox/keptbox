package io.flutter.plugins.videoplayer;

import androidx.media3.exoplayer.DefaultLoadControl;

/**
 * KeptBox: when a film starts to play. ExoPlayer waits for 2.5 s of it first; a phone's film at 20-50 Mbit/s
 * is many megabytes of that, seconds over Wi-Fi (a 20-minute film took 4-5 s to start, the owner,
 * 2026-12-09). It starts at 0.75 s here; after running dry it waits for 2 s, so it does not stop and go.
 */
public final class KeptLoad {
  public static final int START_MS = 750;
  public static final int AFTER_DRY_MS = 2000;

  private KeptLoad() {}

  public static DefaultLoadControl.Builder builder() {
    return new DefaultLoadControl.Builder()
        .setBufferDurationsMs(
            DefaultLoadControl.DEFAULT_MIN_BUFFER_MS,
            DefaultLoadControl.DEFAULT_MAX_BUFFER_MS,
            START_MS,
            AFTER_DRY_MS);
  }
}
