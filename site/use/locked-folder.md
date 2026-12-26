# The locked folder

The locked folder is for photos and videos you do not want anyone to come across while they are looking at something else on your
phone. What is in it is shown nowhere else in KeptBox: not in Photos, not in search, not in albums.

It is a lock, not encryption. Whoever runs the server can read these files, as they can read your others. For what nobody else may
ever read there is [the vault](/use/vault).

## Put something in

- **In the locked folder itself:** press **+** at the top and choose. On the phone they come from its own gallery, from KeptBox or from
  an album of either; in the browser from KeptBox.
- **On the phone:** select photos or videos, open **⋮** and choose **Move to locked folder**. It is also in the menu of a single
  photo or file.
- **In the browser:** select them in **Photos** or in **My files** and choose the same.

You are asked first, because more happens than a move:

- They leave their albums, and links to them stop working. Neither comes back when you take them out again.
- Your other synced devices remove their copies.
- On the phone, the copies in its gallery are deleted for good. Android asks you to allow that. KeptBox first makes sure that the
  server holds exactly the same file; if it cannot, the copy stays and you are told.
- Photos and videos that are only on this phone are not uploaded. KeptBox moves them into its own storage on the phone, which no gallery
  and no other app can see. This needs no connection, and you need not wait for it: they leave the screen at once. Until Android has
  asked you, they are still in the phone's gallery.

If you have another copy of the same photo in some other folder, that one is not locked.

## Open it

- **On the phone:** the folder icon with a lock at the top of **Photos**, or **Locked folder** in the settings under Security. The
  first time it asks for your account password, and after that your fingerprint or the phone's PIN opens it. A phone without a
  screen lock cannot open it.
- **In the browser:** **Locked folder** in the menu, below **Photos**, with your account password.

It closes when you leave it, a minute after you leave the app, and after about ten minutes in which you do nothing. Screenshots are
off while it is open, and what is on your server is not kept on the phone.

A video there goes on when you leave the app, in a small window or with the sound only. If you do not want that, turn it off in the
video's own menu; the setting for your other videos does not count here.

## Back up what is only on your phone

The mark in the corner of each photo says where it is: a crossed-out cloud means only on this phone, a cloud means in KeptBox, and an
arrow means on its way there.

**What is only on this phone is lost if you remove KeptBox from the phone, clear its data or lose the phone.** To have it on your server
too, select it and choose **Back up**, or tap the cloud at the top of the folder for everything at once. It goes straight into the locked
folder of your server, where nobody sees it either. The copy on the phone goes once the server holds exactly the same file and you have
left the folder.

Without a connection the locked folder still opens with the phone's own lock, and shows what is on that phone. What is on your server joins
by itself when it is reached. If you sign out, the photos on the phone stay there and are back when you sign in with the same account.

## Before you remove the app

Open **Settings** and choose **Before you remove the app**, at the bottom. It shows what is only on this phone and would be deleted with the
app. You can back it up to your server, or put it back in the phone's gallery, which needs no connection. When nothing is left it says that
you can remove the app. A new version installed over the old one deletes nothing.

## Take it out, or delete it

Select what you want and choose **Take out of the locked folder**: each goes back to the folder it was in, and what is only on this phone
goes back to the phone's gallery. **What you delete there is
gone.** It does not go to the trash, where it would be seen.

## Good to know

- Backups of your server have these files too, in a folder named “Locked folder”. What is only on your phone is not in them.
- Files on [attached disks](/run/disks) and files other people shared with you cannot be locked.
- If a computer keeps the folder they were in, their copies there go into the trash of that computer (`.keptbox/trash` in the folder). The
  program asks whether to delete them. They are not deleted by themselves, and each only if your server still has the very same file.
- The storage overview says how much room the locked folder takes.
