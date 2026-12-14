# The promo video

About a minute of KeptBox, 16:9 (`Promo`) and 9:16 (`PromoVertical`), made with
[Remotion](https://www.remotion.dev) from real screens of a KeptBox server with a made-up family's library,
cut to the beat of the music. Everything in it can be made again from this folder: the photos are
free-to-use photographs, the documents and people are made here, the song is our own and the
narration is read by an ElevenLabs voice, through Voyslity (the video's) or SesLab.

1. **The library.** On a machine with Pillow, LibreOffice and ffmpeg:

       python3 -I promo/dataset/photos.py LIB --today 2026-12-06
       python3 -I promo/dataset/library.py LIB

   `LIB/credits.txt` says who took each photo.

2. **A server with it.** Start a KeptBox on `127.0.0.1` with `--public-url https://kept.home`, make the
   user `deniz` (password `correct horse battery`, quota 200 GB), copy `LIB`'s folders into
   `deniz`'s files folder and wait until Photos, the map, faces and search have caught up. For the family
   on the admin page, two more: `can` (300 GB) and `nermin` (50 GB), each with some photos; give `deniz`
   the full name "Deniz Aksoy". For Rewind, move the `Backups` folder to the trash and back, and note a
   moment before (the screen shows it gone then, on the way back).

3. **The web screens.** With the web app's packages installed (`cd web && pnpm install`):

       node promo/video/shoot.mjs http://127.0.0.1:18081 promo/video/public/shots

   A screen that fails is saved as `failed-NAME.png`; take it again with `... public/shots NAME`. The
   `vault` shot makes deniz's vault the first time (its password is in the script) and puts seven made-up
   files in it. `rewind` wants `RW_TIME` (that moment, as the Rewind page's `time`) and `RW_ROOT`
   (deniz's root folder ID) in the environment.

4. **The phone screens.** In an emulator with the app signed in as `deniz` (the server is `10.0.2.2`
   there), take the home and Photos screens as `public/shots/phone-home.png` and `phone-photos.png`
   (`adb exec-out screencap -p > FILE`), and the backup page with a camera album turned on as
   `phone-backup.png`. A new album the app sees at once: copy the photos in, then
   `adb shell content call --uri content://media --method scan_volume --arg external_primary`.
   **Faces**: two of the library's photos with a face the server found, 1600 px wide, as
   `public/faces/a.jpg` and `b.jpg`; the face's box (from the server's `faces` table, as fractions of the
   photo) goes next to its file in the photos scene of `src/Promo.tsx`.

5. **The wall of photos** the video opens with: 74 small photos (240×160) as `public/wall/0.jpg` …
   `73.jpg`. Ours are picsum.photos thumbnails of free photographs (Unsplash), picked by hand, e.g.
   `curl -L -o public/wall/0.jpg https://picsum.photos/id/ID/240/160`; any free photos will do.

   **Memories**: 18 of the library's photos with people, trips and evenings, 1280 px high, as
   `public/mem/0.jpg` … `17.jpg` (the prints behind "Memories", the cover, and the last rush of pictures).

6. **Music, font, logo.** The song is our own: `music.go` plays it note by note (oscillators, noise, echo; no
   samples), written to the film's scenes. Nobody can claim it, which matters: YouTube keeps a Short of more than
   a minute off the site while anyone claims its music, and the free song of the earlier cuts was claimed. Two
   versions of it: as it is, and with the voice's own range turned down, for under the voice:

       mkdir -p promo/video/public/music && go run promo/video/music.go promo/video/public/music/full.wav
       cd promo/video/public/music
       ffmpeg -i full.wav -af "equalizer=f=450:t=o:w=1.2:g=-5,equalizer=f=1500:t=o:w=1.8:g=-9,equalizer=f=3500:t=o:w=1.4:g=-8,volume=-2.5dB" bed.wav

   A second word after the file's name (`go run … full.wav stats`) prints how loud each part is, scene by scene.
   If the scenes' lengths change, so must the beats at the top of `music.go` and `rise` and `last` of `SONG` in
   `src/Promo.tsx`. For a song from elsewhere, `python3 -I promo/video/beats.py SONG.mp3 OUT.json` gives its tempo,
   beats and loudness; look first whether someone has registered it with YouTube. Every scene starts on a beat.
   The music stays level under the voice, short pauses too, and is let go in two scenes where nobody talks
   (`BREAKS`). Only the music changed? Render the sound alone (`--codec=wav`) and put it under the film's picture.

       cp web/node_modules/@fontsource-variable/inter/files/inter-latin-wght-normal.woff2 promo/video/public/inter.woff2
       cp web/static/favicon.svg promo/video/public/logo.svg

7. **Narration.** One line per scene in `video/voice.txt`, read in one go, so that the tone stays the same
   from line to line, then cut into the lines. Two services read the same ElevenLabs voice; their keys are
   read from the environment only:

       VOYS_KEY=... python3 -I promo/video/voice.py VcxG3gS9LOeusVhjV6fs ONE --one
       SESLAB_KEY=... python3 -I promo/video/seslab.py VcxG3gS9LOeusVhjV6fs ONE/seslab.mp3

   Voyslity reads with ElevenLabs v3 and gives two readings (`one.mp3`, `one-b.mp3`): split the better.
   SesLab reads with its `voice-natural` model (this voice is not offered with v4), a credit a character.
   Cut each at its pauses:

       python3 -I promo/video/split.py ONE/one.mp3 OUT --cuts 2.45,7.69,9.77,...

   Without `--cuts` it finds the cuts itself (the pauses, weighed by where each line should end), but a
   line with a long pause inside ("You do. With KeptBox.") can fool it: listen, or look at the pauses it
   prints, and give the cuts by hand. split.py trims each line and makes them even in loudness; the video
   plays them 6% faster (`public/voice3/voys/NAME.mp3`, `public/voice3/seslab/NAME.mp3`):

       ffmpeg -i OUT/NAME.mp3 -af atempo=1.06 -ar 44100 -b:a 192k public/voice3/voys/NAME.mp3

   Voyslity answers only asynchronously since 2026-12 (`"async": true`, then `?action=status&job_id=`); `voice.py`
   does so.

   Measure the lines (`ffprobe`) and the pauses within them into `VOICE` in `src/Promo.tsx`
   (`secs`, and `cues` for the words that come up on screen as they are said). The scenes' lengths follow.

8. **Render**, then bring the sound up to the web's usual loudness (`master.sh`; the picture is kept):

       cd promo/video && pnpm install
       npx remotion render src/index.ts Promo out/raw.mp4 --crf=17
       ./master.sh out/raw.mp4 out/keptbox-promo-16x9.mp4

   `PromoVertical` is the 9:16 one. The video's first frame is its cover, which most players show before it
   plays; as a picture of its own: `npx remotion still src/index.ts Cover out/cover.png` (`CoverVertical`).
   `npx remotion studio src/index.ts` shows it while editing. The scenes, their words and their order are
   the list at the top of `src/Promo.tsx`.
