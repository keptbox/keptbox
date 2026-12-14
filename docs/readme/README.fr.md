<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="Logo KeptBox">

# KeptBox

### Vos fichiers, chez vous.

Un espace rapide, privé et auto-hébergé pour vos fichiers et photos :<br>
une application web et une application Android, un seul petit serveur qui vous appartient.

[![Dernière version](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Licence : AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Serveur : Go](https://img.shields.io/badge/server-Go-00add8)
![Applications : Web · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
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
[Feuille de route](#prochaines-étapes) ·
[Soutenir](#soutenir-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/files.jpg" width="100%" alt="Fichiers et dossiers dans l'application web">
</p>

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/document.jpg" alt="Un document Word ouvert dans le navigateur"></td>
    <td width="33%"><img src="../../docs/assets/search.jpg" alt="Recherche par nom et dans le contenu des documents"></td>
    <td width="33%"><img src="../../docs/assets/share.jpg" alt="Lien de partage avec mot de passe et date d'expiration"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/vault.jpg" alt="Le coffre, illisible pour le serveur"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind : vos fichiers tels qu'ils étaient"></td>
    <td><img src="../../docs/assets/photos.jpg" alt="La page Photos de l'application web KeptBox : une chronologie des photos d'une famille classées par date"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/map.jpg" alt="Photos sur une carte"></td>
    <td><img src="../../docs/assets/music.jpg" alt="Lecture de musique dans le navigateur"></td>
    <td><img src="../../docs/assets/administration.jpg" alt="Personnes, disques et sauvegardes"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Écran d'accueil de l'application Android : espace libre, dernières photos et fichiers">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Mes fichiers sur le téléphone">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="La page Sauvegarde de l'application">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Photos dans l'application Android">
</p>

<p align="center"><sub>Bibliothèque d'une famille fictive. Les photos proviennent d'Unsplash (voir <a href="#remerciements">Remerciements</a>).</sub></p>

---

KeptBox garde vos fichiers et vos photos chez vous : vos
fichiers sur votre propre disque, vos photos sauvegardées depuis votre téléphone, le partage en
famille, et aucun intermédiaire. Pas de publicité, pas de télémétrie, pas de compte chez nous.

Il est conçu pour le petit boîtier sous la télé : **un seul programme, pas de serveur de base de
données, pas de Redis, pas de cron**. Un Raspberry Pi 4 ou un VPS de 1 Go suffit.

## Pourquoi KeptBox

| | |
|---|---|
| 🗂️ **Vos fichiers restent de simples fichiers** | Chaque fichier est un fichier classique sur votre disque. Si vous arrêtez d'utiliser KeptBox, vos dossiers restent là. Copiez des fichiers avec un gestionnaire de fichiers, rsync ou SMB : ils apparaissent en quelques secondes. |
| ⚡ **Un seul petit programme** | Un unique binaire Go qui embarque l'application web. Rien d'autre à installer, mettre à jour ou maintenir en service. |
| 🛡️ **Des mises à jour sans risque pour vos données** | Chaque nouvelle version copie la base de données avant de la modifier, effectue la migration depuis n'importe quelle version antérieure et refuse de toucher à une base issue d'une version plus récente. Testé sur des dossiers de données créés par de vraies anciennes versions. |
| 🗑️ **Rien n'est supprimé en silence** | Tout passe par la corbeille, les anciennes versions sont conservées et un dossier peut être restauré dans son état à n'importe quelle date. Un disque non monté n'est jamais interprété comme « tout a été supprimé ». |
| 🔄 **Une synchronisation fiable** | Identifiants de fichiers stables, révisions et journal des modifications sur le serveur. Les renommages sont suivis, les deux versions d'un conflit sont conservées et les envois interrompus reprennent. |
| 🔒 **Privé par conception** | Clés d'accès (passkeys), connexion en deux étapes, coffre-fort chiffré illisible par le serveur, liens de partage avec mot de passe et date d'expiration. |

## Ce que vous obtenez

**Fichiers** : dossiers, envois avec reprise quelle que soit la taille, corbeille, historique des
versions, retour à une date donnée, favoris, recherche par nom et dans le contenu des documents,
aperçu des images, vidéos, fichiers audio, PDF, texte, archives ainsi que des fichiers Word, Excel
et PowerPoint, directement dans le navigateur.

**Photos** : une chronologie par date, une carte, des albums partagés avec d'autres personnes, et
les personnes présentes sur vos photos détectées et regroupées, sur votre propre serveur.

**Sauvegarde du téléphone** : l'appareil photo et n'importe quel dossier de votre choix (WhatsApp
inclus), en arrière-plan, tout en conservant les albums du téléphone en tant qu'albums.

**Partage** : liens avec mot de passe et date d'expiration, dossiers partagés avec d'autres comptes,
albums.

**Pour l'administrateur familial** : comptes avec quotas de stockage, plusieurs disques (partagés ou
un par personne), sauvegarde chiffrée vers un second disque, SQLite ou PostgreSQL (que KeptBox peut
installer et exécuter lui-même), WebDAV pour tout gestionnaire de fichiers et rclone, import depuis
Google Takeout, Dropbox, Immich et d'autres serveurs WebDAV.

**Langues** : anglais et turc, ainsi que l'allemand, l'arabe, le chinois, l'espagnol, le français, le
japonais, le portugais et le russe (traductions automatiques). [Aidez à en corriger une](https://keptbox.github.io/keptbox/fr/about/translating), ou ajoutez la vôtre.

## Démarrer en une minute

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Ouvrez `http://<your server>:8080` et créez le compte administrateur. Vos fichiers sont enregistrés
dans `./data/files/<username>/`.

Depuis l'extérieur de chez vous, en HTTPS : Tailscale (le plus simple), Cloudflare Tunnel, Caddy ou
nginx, chacun avec une configuration testée. **[La documentation](https://keptbox.github.io/keptbox/fr/)** détaille ces options, chaque
fonctionnalité, les sauvegardes, les mises à jour et le dépannage. [Le guide d'installation](../../docs/install.md) est aussi là, en une seule page.

## Applications

| | |
|---|---|
| **Web** | Tout, dans n'importe quel navigateur. Inclus avec le serveur. |
| **Android** | Fichiers, photos, sauvegarde, fichiers hors ligne, coffre-fort, partage. L'APK est disponible sur la page [Releases](https://github.com/keptbox/keptbox/releases/latest), et Obtainium se charge de le tenir à jour. Google Play et F-Droid arrivent bientôt. |
| **Bureau** *(à venir)* | Des dossiers synchronisés à l'identique entre votre ordinateur et votre serveur, dans les deux sens. Un aperçu Linux est en cours de test, avec Dolphin indiquant sur chaque fichier s'il est conservé ; Windows et macOS suivront. Voir [les prochaines étapes](#prochaines-étapes). |
| **iOS** | En cours. |
| **Tout le reste** | WebDAV : Windows Explorer, macOS Finder, Dolphin, Nautilus, rclone. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Télécharger sur GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Télécharger sur Obtainium" height="40"></a>
</p>

L'application et le serveur vous préviennent lorsqu'une nouvelle version est disponible, et ne font
confiance qu'aux versions signées avec la clé KeptBox. La mise à jour se fait en une commande, ou en un clic dans Administration lorsque KeptBox peut remplacer son propre programme.

## Une sécurité vérifiable

Un serveur de fichiers contient ce qui compte le plus pour chacun ; c'est pourquoi tout ce qui
appuie les affirmations ci-dessus se trouve dans ce dépôt, prêt à être lu et exécuté :

- **Plus de 2 000 tests automatisés, exécutés avant chaque commit.** 889 tests Go pour le serveur
  (toute la suite étant rejouée une seconde fois sur PostgreSQL), 269 tests navigateur qui parcourent
  la véritable application web et 903 tests pour l'application Android. Aucune modification n'est
  intégrée tant que tous ne passent pas.
- **Des tests eux-mêmes testés.** Le code qui protège les fichiers, les comptes et les partages est
  volontairement cassé, une règle à la fois, pour prouver qu'un test échoue quand il le doit : plus
  d'une centaine de ces tests de mutation à ce jour, chacun documenté avec ce qu'il a cassé.
- **Attaqué, pas seulement testé.** La connexion, les liens de partage, les envois via des liens, le
  coffre-fort et tout ce qui lit des fichiers provenant de tiers disposent de tests qui cherchent à
  les mettre en défaut, ainsi que de revues écrites :
  [le partage](../../docs/reviews/2026-11-sharing-review.md), [le coffre-fort](../../docs/reviews/2026-11-vault-review.md),
  [tout le code source, avant la première version](../../docs/reviews/2026-12-before-release.md).
- **Chaque décision est consignée.** 62 [dossiers de décision d'architecture](../../docs/adr/)
  expliquent ce qui a été choisi et à quel prix.
- **Les erreurs sont aussi documentées.** [Leçons de sécurité](../../docs/security-lessons.md) et un
  [modèle de menaces](../../docs/threat-model.md).
- **Signaler une faille :** consultez [SECURITY.md](../../SECURITY.md).

La version 0.9 est la première rendue publique, après un usage quotidien sur un vrai serveur domestique. Un audit externe n'a pas encore été fait et figure
dans la liste ci-dessous. Gardez une sauvegarde, comme avec n'importe quel stockage : KeptBox en fait une chaque nuit si vous lui donnez un emplacement.

**Quelque chose ne va pas, ou vous manque ?** [Signalez un problème](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) ou
[suggérez une idée](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Chaque signalement est lu.

## Prochaines étapes

- **Application de bureau** : sortie de phase de test du client Linux, avec fichiers à la demande
  (tout ce qui est sur le serveur visible sur votre ordinateur, téléchargé à l'ouverture) ; puis
  Windows et macOS
- **Application iOS**
- **KeptNotes** : des notes rangées comme de simples fichiers Markdown dans vos propres dossiers, pour que
  la recherche, le partage, la sauvegarde et le coffre fonctionnent aussi avec elles
- Publication sur **Google Play** de l'application Android
- **Un audit de sécurité externe**
- Édition de documents bureautiques dans le navigateur, en intégration optionnelle

Dans l'ordre, et comment donner votre avis : [la feuille de route](https://keptbox.github.io/keptbox/fr/about/roadmap).

## Comment c'est construit

KeptBox est le travail d'équipe d'un ingénieur logiciel et de Claude, une IA. L'ingénieur décide de ce que
KeptBox est et de ce qu'il doit procurer, l'utilise chaque jour sur un vrai serveur domestique et de vrais téléphones, essaie chaque
version, et renvoie ce qui ne va pas assez loin. Claude écrit la majeure partie du code. Des centaines d'allers-retours, et non un seul
prompt, l'ont mené jusqu'ici. Ce qui garantit la fiabilité, c'est le filtre par lequel passe chaque changement, quel qu'en soit
l'auteur : la suite de tests complète ci-dessus, les tests de mutation, et une justification écrite
pour chaque décision ([ADR](../../docs/adr/)). Ne nous croyez pas sur parole : les tests, les revues et les dossiers de décision sont
tous ici, prêts à être lus et exécutés.

```
api/       OpenAPI contract, the source of truth for all clients
server/    Go server (single binary, embeds the web app) and the desktop client
web/       SvelteKit web app
mobile/    Flutter app
desktop/   desktop notes and the Dolphin plugins
site/      the documentation site
deploy/    Dockerfile, compose file, Caddy, nginx and systemd configurations
docs/      decision records, guides
tools/     the checks and release scripts
```

Compiler depuis les sources nécessite Go 1.27+, Node.js 24+ et pnpm : `make build` produit
`./bin/kept`, `tools/check.sh` lance toutes les vérifications. Voir
[CONTRIBUTING.md](../../CONTRIBUTING.md).

## Soutenir KeptBox

KeptBox est gratuit et open source, et le restera : les fonctionnalités dont les gens ont besoin ne
seront jamais payantes, et aucune fonctionnalité gratuite ne passera derrière un mur payant. Pas de
publicité, pas de télémétrie, pas d'investisseurs : le projet est financé par celles et ceux qui
l'utilisent. S'il vous est utile, vous pouvez l'aider à continuer :

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Offrir un café" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

Cryptomonnaies et utilisation des fonds : [docs/funding.md](../../docs/funding.md). Ne faites
confiance qu'aux adresses figurant dans ce fichier dans ce dépôt.

## Licence

- Code : [GNU AGPL v3](../../LICENSE). Utilisez-le, modifiez-le et hébergez-le librement. Si vous
  le distribuez ou le proposez en tant que service réseau, publiez vos modifications sous la même
  licence.
- Le nom et le logo KeptBox sont des marques déposées, non couvertes par la licence du code :
  [TRADEMARK.md](../../TRADEMARK.md).
- Les contributions sont acceptées dans le cadre de l'[accord de licence de contributeur (CLA)](../../CLA.md).

## Remerciements

Les photos des captures d'écran et de la vidéo promotionnelle sont réalisées par des photographes
sur [Unsplash](https://unsplash.com) et servies par [Lorem Picsum](https://picsum.photos). L'auteur
de chacune est listé par [promo/dataset/photos.py](../../promo/dataset/photos.py) dans le fichier
`credits.txt` qu'il génère. Comment la vidéo est réalisée : [promo/README.md](../../promo/README.md).
Merci à eux, ainsi qu'aux projets open source sur lesquels repose KeptBox : Go, SQLite, PostgreSQL,
Svelte, Flutter et les bibliothèques listées dans `go.mod`, `package.json` et `pubspec.yaml`.
