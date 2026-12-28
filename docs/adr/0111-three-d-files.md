# ADR 0111: 3D models drawn in the browser

Status: accepted · 2026-12-26 (the owner). For 0.10.5. Goes on from ADR 0043 (Word, Excel and PowerPoint read in the browser).

## Context

Whoever makes games or prints things keeps `.glb`, `.gltf`, `.obj`, `.stl` and `.blend` files, and had to download each to see which one it was. The question was whether a
look at them would be too much for a home server.

## Decision

**The visitor's browser draws, the server only gives the file.** `three` (MIT) reads `.glb`, `.gltf`, `.obj` and `.stl`. It is a chunk of its own, loaded when such a file is
opened, and no page carries it otherwise. Nothing is drawn while nothing moves. Up to 128 MB with all that belongs to a model; larger ones are downloaded.

**A model may take only so much** (`model-limits.ts`). A file of a few hundred bytes can say that it has fifty million points, that one shape stands in a million places, or carry a picture of
30,000 × 30,000 pixels, and the small pictures in a list are drawn without anybody opening one: whoever may put a file into a shared folder could have kept its owner out of it. What a file
says of itself is added up before the library makes room for it, the size of a picture is read from its first bytes, and past the limit it is not drawn. The limits for a list are far smaller
than for a model that somebody opened. A picture is what its bytes say (PNG, JPEG, WebP, GIF, BMP), not what the model says of it: a drawing (SVG) is none.

**Blender is not installed.** A `.blend` can be drawn by Blender only, which is hundreds of megabytes and slow without a graphics card. Blender puts a small picture into most files it
saves. The server takes that out (`internal/preview/blend.go`: plain, gzip and zstd, both sizes of address, the new header since 5.0) without reading the scene: no more than
the first 8 MB. A file without one says so.

**The phone app shows the small picture and draws nothing.** It asks for the one that the browser or the server made; until there is one, the file has its icon. A model is
opened in another app, or turned in the phone's browser.

**A file is read as it was meant, not as most are** (`model-gltf.ts`, `model-obj.ts`). The library fills the notch of an `.obj`'s face, draws all of a part as lines for one loose line in it, knows one way to write
the options before a picture's name and looks for it beside the shapes only, and mixes up points that lie among others and are put right in another place. Those are put in order before it reads them. Names are
compared without capitals and with ü as one sign or two. Left out: the shine and height pictures of an `.mtl`, animations of materials.


**Pictures are unpacked beside the page** (`createImageBitmap`), for a list no larger than 1024 pixels: one of 8,300 × 8,300 stopped the page for six seconds. What a browser breaks down over while it makes a small picture is
written down before it begins, and not tried again at the next visit.

**A model leads nowhere.** It is anyone's file (a share link, a shared folder), and it names other files. Those are looked for by name below the model's own folder, through the
rights of whoever looks: `lookBeside`. An address on the web, a way up or a whole path is never asked for; of such a path only the last name counts, looked for in the model's own
folder, as models name the folders of the computer they were made on. Everything found is put into one GLB before the library sees it (`wholeGltf`), so that nothing in it can
be followed. A test names five addresses in every way a model can and counts what the browser asks for.

**The page's rules stay as they are.** The library's own ways to unpack Draco and meshopt use WebAssembly and workers made of text, which the Content-Security-Policy does not let run. Both
come in plain JavaScript too, slower and good enough for a look. Pictures packed for the graphics card (Basis, KTX2) and AVIF are left out, and the view says so.

**What is missing is said.** Shapes in a file that is not there: the view names it. Pictures that are not there: the model is drawn without them, with a line that says which.

**Where downloads are counted**, on a share link with a limit, nothing is looked for beside a model: each of its pictures would take a download away from the visitor.

**Small pictures in the lists** are made by the owner's browser, once, and kept by the server, as for films and PDFs (ADR 0006). All of a model has to be fetched for it, so only up
to 12 MB with what belongs to it, and not over mobile data or where the browser is told to save data. A model that came in the
last ten minutes and lacks a file waits: a folder is uploaded file by file, and the picture would be kept without its colours.

All models are in the same light. The lights in a file are made for the program it comes from, and were far too bright or black here.

## Not

- `.fbx`, `.dae`, `.3ds`, `.ply`, `.usdz`: they have the icon and are downloaded.
- The phone app opens these files in another app, as before.
- Editing, measuring, taking a model apart.
