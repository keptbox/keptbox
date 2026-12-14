---
description: Install KeptBox on CasaOS, ZimaOS, Portainer, Dockge and other home server systems with one compose file.
---

# On a home server system

CasaOS, ZimaOS and similar systems give your server a page with apps on it. They run Docker apps, so they run KeptBox.

## CasaOS and ZimaOS

1. Open the **App Store**, then **Custom Install**, and choose the button to import.
2. Paste this file under **Docker Compose** and confirm:

<<< ../../deploy/casaos/docker-compose.yml

3. Install it, and open KeptBox from the start page.

Your files are in `/DATA/AppData/keptbox/data/files/<username>/`. To keep them on another disk, change the part before the `:` in the volume
before you install, such as `/DATA/AppData/keptbox/data` to `/mnt/hdd/keptbox`.

::: tip In the store itself
KeptBox is not in their app stores yet. It will be offered to them after the first release.
:::

## Portainer, Dockge and others

Any system that takes a Docker Compose file can run KeptBox. Make a new stack and paste this one:

<<< ../../deploy/compose.yml

The folder `./data` is then beside the stack's file. Write a full path in its place if you want your files somewhere else.

Next: [First steps](/start/first-steps).
