<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="Logo de KeptBox">

# KeptBox

### Vos fichiers, chez vous.

Votre propre cloud privé pour vos fichiers, vos photos, votre musique et la sauvegarde de votre téléphone.<br>
Un petit serveur sur un ordinateur qui vous appartient, avec des applications pour le web, Android, Windows, macOS et Linux.<br>
Gratuit et open source.

[![Dernière version](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Licence : AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Serveur : Go](https://img.shields.io/badge/server-Go-00add8)
![Applications : Web · Android · Windows · macOS · Linux](https://img.shields.io/badge/apps-web%20·%20Android%20·%20Windows%20·%20macOS%20·%20Linux-555)
[![Soutenir](https://img.shields.io/badge/sponsor-♥-db61a2)](#soutenir-keptbox)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
[Deutsch](README.de.md) · **Français** ·
[Português](README.pt.md) · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*Ceci est une traduction ; le README en anglais fait référence.*

**[Documentation](https://keptbox.github.io/keptbox/fr/)** ·
[Démarrer](#démarrer-en-une-minute) ·
[Fonctionnalités](#ce-que-vous-obtenez) ·
[Applications](#applications) ·
[Sécurité](#une-sécurité-vérifiable) ·
[Feuille de route](#la-suite) ·
[Soutenir](#soutenir-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/hero.jpg" width="100%" alt="Fichiers et dossiers dans l'application web">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 Mo</b><br>de mémoire au repos</td>
    <td align="center"><b>1 programme</b><br>aucune base de données à configurer</td>
    <td align="center"><b>10 langues</b><br>et la vôtre est la bienvenue</td>
    <td align="center"><b>3 800+ tests</b><br>avant chaque modification</td>
    <td align="center"><b>0</b><br>publicité, traceur, offre payante</td>
  </tr>
</table>

## Pourquoi KeptBox

- 📱 **Votre téléphone se sauvegarde tout seul.** Appareil photo, WhatsApp et tous les dossiers de votre choix, en arrière-plan, sur votre propre disque.
- 🖼️ **Retrouvez facilement chaque photo.** Une chronologie, les personnes qui figurent sur les photos, une carte, des albums, des souvenirs et la recherche par mots visibles sur une image.
- 💻 **Sur votre ordinateur aussi.** Un programme pour Windows, macOS et Linux synchronise vos dossiers dans les deux sens ou les sauvegarde simplement.
- 🗂️ **Vos fichiers restent de simples fichiers.** Des dossiers ordinaires sur votre disque, accessibles par n'importe quel programme. Si vous cessez d'utiliser KeptBox, tout reste là.
- 🪶 **Assez léger pour un vieil ordinateur.** Environ 60 Mo de mémoire au repos. Un Raspberry Pi 4 ou un serveur avec 1 Go suffit largement.
- ⏪ **Supprimé par erreur ? Revenez en arrière.** Corbeille, anciennes versions et Rewind, qui remet un dossier entier dans l'état où il était à une date antérieure.
- 🔒 **Vraiment privé.** Clés d'accès (passkeys), connexion en deux étapes et un coffre-fort chiffré que même votre serveur ne peut pas lire.
- 👨‍👩‍👧 **Pensé pour toute la famille.** Un compte et une limite de stockage pour chacun, des dossiers et albums partagés, ainsi que des liens protégés par mot de passe et date d'expiration.
- 🚚 **Facile d'emménager.** Importez tout depuis Nextcloud, ownCloud, Immich, Dropbox, Google Takeout ou un NAS.

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/photos.jpg" alt="La page Photos de l'application web KeptBox : une chronologie des photos d'une famille par date"></td>
    <td width="33%"><img src="../../docs/assets/map.jpg" alt="Photos sur une carte"></td>
    <td width="33%"><img src="../../docs/assets/my-files-dark.jpg" alt="Mes fichiers"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/share.jpg" alt="Un lien de partage avec mot de passe et date d'expiration"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind : vos fichiers tels qu'ils étaient"></td>
    <td><img src="../../docs/assets/vault.jpg" alt="Le coffre-fort, illisible par le serveur"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="L'accueil de l'application Android : espace libre, dernières photos et fichiers">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Mes fichiers sur le téléphone">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="La page Sauvegarde de l'application">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Les photos dans l'application Android">
</p>

<p align="center"><sub>La bibliothèque d'une famille fictive. Les photos proviennent d'Unsplash (voir <a href="#remerciements">Remerciements</a>).</sub></p>

## Démarrer en une minute

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Ouvrez `http://<votre serveur>:8080` et créez votre compte. C'est tout : vos fichiers se trouvent dans `./data/files/<utilisateur>/`.

Pas de Docker, ou vous souhaitez y accéder depuis l'extérieur de chez vous ? **[La documentation](https://keptbox.github.io/keptbox/fr/)** présente chaque méthode étape par étape.

## Ce que vous obtenez

| | |
|---|---|
| **Photos et vidéos** | Une chronologie par jour, par mois et par année, les personnes qui figurent sur les photos et vidéos, une carte, des albums, les souvenirs du même jour les années précédentes, des photos animées, un diaporama, la rotation et le recadrage. La recherche retrouve les mots écrits sur une photo. Si vous activez cette option, votre serveur reconnaît les visages et lit les mots sur place (cela demande plus de mémoire). |
| **Nettoyage** | Photos presque identiques, photos floues, captures d'écran, fichiers identiques, les plus volumineux et les plus anciens. Vous choisissez ce que vous supprimez. |
| **Sauvegarde du téléphone** | Les nouvelles photos, les vidéos et les dossiers de votre choix sont envoyés en arrière-plan, une seule fois, avec reprise après une coupure. Wi-Fi uniquement, limite de données mobiles, dossiers par album ou par date. Une fois les deux copies comparées, choisissez Libérer de l'espace sur le téléphone. |
| **Fichiers** | Envois de fichiers de toute taille avec reprise automatique, recherche par nom et dans les documents, favoris. Les fichiers PDF, Word, Excel et PowerPoint, les vidéos, la musique, les notes Markdown, les archives et les modèles 3D s'ouvrent directement dans le navigateur. |
| **Ordinateurs** | Synchronisation ou simple sauvegarde des dossiers sous Windows, macOS et Linux, avec des icônes d'état sur les fichiers. Sous Linux, les fichiers sont aussi disponibles à la demande. WebDAV pour le reste. |
| **Musique** | Vos morceaux par album, artiste et dossier, avec les pochettes, une file d'attente, un minuteur de sommeil et des morceaux disponibles hors ligne sur le téléphone. |
| **Partage** | Liens avec mot de passe, date d'expiration et limite de téléchargements, liens de dépôt, dossiers et albums partagés avec les utilisateurs de votre serveur. |
| **Confidentialité** | Un coffre-fort chiffré, un dossier verrouillé, des clés d'accès, la connexion en deux étapes et un mot de passe d'application par programme. |
| **Annuler** | Corbeille, anciennes versions et Retour dans le temps pour un dossier entier. |
| **Administration** | Un compte et une limite de stockage par personne, plusieurs disques (même s'ils contiennent déjà des fichiers), une sauvegarde chaque nuit sur un autre disque ou une sauvegarde chiffrée dans le cloud, des mises à jour signées. SQLite intégré, ou PostgreSQL si vous préférez. |

Découvrez **[tout ce que fait KeptBox](https://keptbox.github.io/keptbox/start/features)**, avec une page pour chaque fonctionnalité.

## Applications

La dernière version est la **0.10.10** ([nouveautés](../releases/0.10.10.md)).

| | |
|---|---|
| **Web** | Tout, dans n'importe quel navigateur. Inclus avec le serveur. |
| **Android** | L'APK est disponible sur la page [Releases](https://github.com/keptbox/keptbox/releases/latest), et Obtainium le maintient à jour. F-Droid et Google Play arrivent bientôt. |
| **Linux** | Garde les dossiers identiques sur votre ordinateur, ou ne fait que les sauvegarder, avec fichiers à la demande : AppImage, .deb, .rpm et Arch, sur la page [Releases](https://github.com/keptbox/keptbox/releases/latest). [Comment l'installer](https://keptbox.github.io/keptbox/use/computer) |
| **Windows** | Le programme de synchronisation et de sauvegarde pour Windows 10 et plus récent, avec des icônes d'état sur vos fichiers : [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe). |
| **macOS** | Le programme de synchronisation et de sauvegarde pour macOS 13 et plus récent, Apple et Intel : [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg). |
| **iPhone, iPad** | L'application web dans le navigateur. Une application dédiée est en préparation. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Télécharger sur GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Télécharger sur Obtainium" height="40"></a>
</p>

## Une sécurité vérifiable

- **Plus de 3 800 tests automatisés** pour le serveur, l'application web et l'application Android sont exécutés avant chaque modification intégrée.
- **Les tests sont eux aussi testés.** Le code qui protège les fichiers, les comptes et les partages est volontairement cassé pour vérifier qu'un test le détecte.
- **Nous l'attaquons nous-mêmes.** La connexion, les liens de partage, les envois de fichiers et le coffre-fort disposent de tests qui tentent d'y pénétrer, et les
  [rapports d'examen](../../docs/reviews/) détaillent ce qui a été trouvé et corrigé.
- **Les mises à jour sont signées,** copient d'abord la base de données et ne touchent jamais à celle d'une version plus récente.
- **Rien n'est caché.** Le [modèle de menaces](../../docs/threat-model.md), les [leçons tirées d'autres failles](../../docs/security-lessons.md)
  et la [raison de chaque décision](../../docs/adr/) se trouvent dans ce dépôt.

Comme pour tout stockage, gardez une deuxième copie. KeptBox fait une sauvegarde chaque nuit si vous lui indiquez un emplacement. Vous avez trouvé une faille ? Consultez [SECURITY.md](../../SECURITY.md).

## Aidez KeptBox à parler votre langue

KeptBox parle anglais, turc, arabe, chinois, français, allemand, japonais, portugais, russe et espagnol. Huit de ces langues ont été
traduites automatiquement, si bien qu'un locuteur natif repère tout de suite ce qui pourrait sonner plus naturel. **Pas besoin d'être programmeur :**
[voici comment corriger une phrase ou ajouter votre langue](https://keptbox.github.io/keptbox/fr/about/translating).

Quelque chose ne fonctionne pas ou manque ? [Signalez un problème](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) ou
[suggérez une idée](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Chaque retour est lu.

## La suite

Fichiers à la demande sur Windows · une application iOS · F-Droid et Google Play · un audit de sécurité externe ·
des notes enregistrées en simples fichiers. Dans l'ordre, et pour donner votre avis : [la feuille de route](https://keptbox.github.io/keptbox/fr/about/roadmap).

## Qui le développe

Un ingénieur logiciel senior, qui décide de ce qu'est KeptBox et de son expérience d'utilisation, l'utilise chaque jour sur un vrai serveur domestique et de vrais téléphones. Chaque modification passe par les mêmes tests et revues, et tout est ici pour être lu et exécuté.

Envie de le compiler vous-même ? Avec Go 1.27+, Node.js 24+ et pnpm, `make build` produit `./bin/kept`. Pour contribuer : [CONTRIBUTING.md](../../CONTRIBUTING.md).

## Soutenir KeptBox

KeptBox est gratuit et le restera : aucune offre payante, aucune publicité, aucun investisseur. S'il vous est utile, vous pouvez aider le projet à continuer :

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Offrez-moi un café" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

Ne faites confiance qu'aux moyens de paiement listés dans [docs/funding.md](../../docs/funding.md) dans ce dépôt.

## Licence

- Code : [GNU AGPL v3](../../LICENSE). Utilisez-le, modifiez-le et hébergez-le librement. Si vous le distribuez ou
  le proposez comme service réseau, publiez vos modifications sous la même licence.
- Le nom et le logo KeptBox sont des marques déposées, non couvertes par la licence du code :
  [TRADEMARK.md](../../TRADEMARK.md).
- Les contributions sont acceptées selon l'[accord de licence de contributeur](../../CLA.md).

## Remerciements

Les photos présentes dans les captures d'écran et la vidéo promotionnelle sont réalisées par des photographes sur
[Unsplash](https://unsplash.com), distribuées via [Lorem Picsum](https://picsum.photos). L'auteur de chacune d'entre elles
est listé par [promo/dataset/photos.py](../../promo/dataset/photos.py) dans le fichier `credits.txt` qu'il génère.
Comment la vidéo est fabriquée : [promo/README.md](../../promo/README.md).
Merci à eux, et merci aux projets open source sur lesquels repose KeptBox : Go, SQLite, PostgreSQL,
Svelte, Flutter ainsi que les bibliothèques listées dans `go.mod`, `package.json` et `pubspec.yaml`.
