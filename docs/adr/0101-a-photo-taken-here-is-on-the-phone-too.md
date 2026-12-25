# ADR 0101: A photo taken in the app is on the phone too

Status: accepted · 2026-12-25.

## Context

A photo or a video taken with **+** went to the server only. The app's copy was deleted once it had arrived. The owner wants both: one on the server and one on the
phone. With no connection such a photo went nowhere at all.

## Decision

**The phone's gallery gets the file at the same moment the upload begins**, into the folder of the phone's own camera (`DCIM/Camera`), as the same bytes. It does not wait for
the server, and the upload does not wait for it. A gallery that refuses is said, and the upload goes on. There is no setting for it. What is taken in the
vault stays out of the gallery.

**It goes to the server once.** The backup sees a new photo in the gallery while the same one is on its way. It cannot find it on the server yet, and would send
it again. So the lengths of all files going by hand are written down (`ByHand.lengths`), before the gallery has the photo and until the server does. The backup leaves
a photo of such a length for its next run and finds it on the server then. It goes by length, not by content: working that out would mean reading a film twice, and a mistake
costs one run. Taken back by the person, or never begun, it goes with the backup like any other photo.

**With the server out of reach it is not lost, and not said to have failed.** The app says that it is on the phone and goes later. Then it goes the way a photo chosen on
the phone goes (`sendByHand`, or `phoneToAlbum` for an album): written down, waiting for the server, taken up by Android's background task when the app is closed. This way
reads the gallery, so it needs the permission to see photos. Without it, that is said. Taken into a folder on screen, it waits in the list of transfers, as every upload into a
folder does.

**The app may end while the camera is open.** Android does that when memory is short, and hands the photo over at the next start. What was being taken and where it was
going is written down before the camera opens (`leftByCamera`). The vault writes nothing there, so its photo never comes into the gallery this way.

**It is one photo on the page of photos.** Once it has arrived, the two are written down as the same, as after a backup.

## Not done

- A photo taken for the vault while Android ended the app is not picked up again.
- When the app is ended in the middle of an upload, the two are joined by the next backup or comparison, not at once.
- Some phones' camera programs may put a copy into the gallery themselves. Then there are two on the phone.
