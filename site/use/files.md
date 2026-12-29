# Files

<Shot name="files" alt="A folder in My files" />

## Adding files

Drag files or folders onto the page, or press **Upload**. A file can be any size. If the connection drops, add the
same file again and the upload goes on where it stopped.

If a file with that name is already there, KeptBox asks. **Replace** keeps the old one as a version, **Keep both**
adds the new one under another name.

Files you copy into `files/<username>/` in the data folder by other means show up too.

## Working with them

Right-click a file or folder, or press its three dots, for everything you can do with it.

<Shot name="file-menu" alt="The menu of a folder" />

| Key | What it does |
|---|---|
| Arrows, Enter | Go through the list, open |
| Space | Select |
| Ctrl A | Select all |
| Esc | Clear the selection |
| Ctrl C, Ctrl X, Ctrl V | Copy, cut, and paste in the folder you open next |
| Ctrl Z | Undo the last of these |
| Delete | Move to the trash |
| Shift Delete | Delete forever, after asking |
| Ctrl K | Search |

On a Mac, use ⌘ in place of Ctrl.

A copy, or a move to another disk, can take a while. A bar shows how far it is, and you can stop it there: what is not done yet stays
where it was. It goes on if you close the page or the app.

## Looking at them

Pictures, video, music, PDF, text, zip files, and Word, Excel and PowerPoint files open in the browser. They are shown,
not edited: to change a document, download it, or open it through [WebDAV](/use/webdav).

3D models open too (`.glb`, `.gltf`, `.obj`, `.stl`): turn them with the mouse or a finger, zoom in, and play their animations. Your browser draws them, so they are no
load for your server. Keep a model's pictures in the folder where it looks for them. A `.blend` shows the small picture that Blender saved in it.

Files are pages in the colour of their type. In *Settings → Appearance* you choose what is on them, letters (PDF, XLS) or symbols, and how your folders look.

A Markdown note (`.md`) is shown laid out, one written in Obsidian too: its links to other notes, pictures, tables and callouts work.

## Finding them

<Shot name="search" alt="Search results by name, and inside files" />

Search looks at names, and inside text files, Word and OpenDocument files, and PDFs that contain text. A scanned page or
a photo is a picture: its words are found once the administrator has turned on [reading text in photos](/run/faces#text-in-photos). Accents do not matter: `cicek` finds `çiçek`. Files in the
[vault](/use/vault) are never searched by the server, which cannot read them.

## Where the room goes

**Storage**, at the foot of the menu, shows your largest folders and files, and helps you clean up. What you delete still counts until it
leaves the trash.
