# video_player_android 2.12.2, with three changes

A copy of [video_player_android](https://github.com/flutter/packages/tree/main/packages/video_player/video_player_android)
2.12.2 (BSD licence, `LICENSE`), used through `dependency_overrides` in `mobile/pubspec.yaml`. Its
example and tests are left out.

**The change** (K539, K724, 2026-11-14): both players build ExoPlayer with `KeptCodecs.renderers`,
which puts AV1 decoders behind Android's old OMX interface last. On a phone with a MediaTek
chip and Android 11, `OMX.MTK.VIDEO.DECODER.AV1` took an AV1 film, failed its set-up
(`failed to setViLTEParameters`) and showed nothing while the sound played; Android's own
`c2.android.av1.decoder`, also on that phone, plays it. The plugin has no way to choose a decoder
from outside, hence the copy. Files changed: `KeptCodecs.java` (new),
`platformview/PlatformViewVideoPlayer.java` and `texture/TextureVideoPlayer.java` (one line each,
marked "KeptBox").

**The second change** (2026-12-09): a film starts to play once 0.75 s of it is there, not ExoPlayer's 2.5 s;
after running dry it waits for 2 s. A phone's film at 20-50 Mbit/s is many megabytes of 2.5 s, seconds over
Wi-Fi: a 20-minute film took 4-5 s to start. `KeptLoad.java` (new) gives the `DefaultLoadControl.Builder`;
both players use it, the back buffer set on it as before (marked "KeptBox").

**The third change** (2026-12-23): films play on with the screen off by this same player, so it keeps the phone and
its Wi-Fi awake while one plays, and pauses when headphones are pulled out. Two lines at the end of the constructor
in `VideoPlayer.java`, marked "KeptBox".

**Updating**: copy the new version's `lib`, `android` (without `src/test`) and `pubspec.yaml` over
this one, then make the same changes and keep `KeptCodecs.java` and `KeptLoad.java`. Drop the copy if the
plugin ever lets one pass a `MediaCodecSelector`.
