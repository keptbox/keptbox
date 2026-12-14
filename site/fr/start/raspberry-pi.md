# Sur un Raspberry Pi

Un Raspberry Pi 4 ou plus récent accueille très bien KeptBox : il est petit, silencieux et consomme peu en restant allumé. Utilisez un système **64 bits** :
`uname -m` doit afficher `aarch64`.

::: tip Nouveau
La version pour Pi a été testée dans un émulateur, mais encore peu sur de vrais appareils. Si quelque chose ne fonctionne pas sur le vôtre, n'hésitez pas à
[nous le signaler](https://github.com/keptbox/keptbox/issues).
:::

1. **Branchez un disque** et utilisez-le pour vos fichiers. Une carte mémoire est petite et s'use vite ; un disque USB ou un SSD vaut mieux.
   [Quel disque choisir](/start/disk) indique quel système de fichiers utiliser et comment le monter au démarrage.
2. **Installez KeptBox** [avec Docker](/start/docker), qui est la solution la plus simple sur un Pi, ou
   [sans Docker](/start/linux), avec le fichier qui se termine par `linux-arm64`.
3. Sans Docker, la reconnaissance des visages sur les photos et les aperçus des vidéos et des PDF nécessitent quelques paquets du système :

   ```sh
   sudo apt install ffmpeg poppler-utils python3-opencv
   ```

   Redémarrez ensuite KeptBox.

La première fois qu'il parcourt une grande photothèque, le Pi est occupé un moment. Vous pouvez tout de même l'utiliser pendant ce temps.
