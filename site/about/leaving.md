# How to leave

You should be able to stop using KeptBox any day and lose nothing. There is nothing to cancel.

## Your files are already there

They are ordinary files in ordinary folders, with their own names, in `files/<username>/` in the data folder. Stop KeptBox, and copy
that folder wherever you like. No program is needed to read it.

## Without access to the server

*Settings → Files → Export all my files* gives you everything as one zip.

## What does not come along

- **The vault.** Its files are encrypted on the disk, so take them out first: select them in the vault, and download them or choose
  **Move to My files**.
- **Albums, names of people, shares and links** are in the database, not in the files. The photos of an album stay in their folders.
- **Old versions and the trash** are in `.kept/` in the data folder, under names that only KeptBox knows. Restore what you still need.

## Removing it

With Docker, run `docker compose down` where `compose.yml` is. With systemd, run `sudo systemctl disable --now keptbox`. Neither touches the
data folder. Delete that yourself, once you are sure that you have your files.
