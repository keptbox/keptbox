# Fichiers

<Shot name="files" alt="Un dossier dans Mes fichiers" />

## Ajouter des fichiers {#adding-files}

Glissez des fichiers ou des dossiers sur la page, ou cliquez sur **Envoyer**. Il n'y a aucune limite de taille. Si la connexion est interrompue, ajoutez de nouveau le même fichier et l'envoi reprendra là où il s'était arrêté.

Si un fichier portant ce nom existe déjà, KeptBox vous demande quoi faire. **Remplacer** conserve l'ancien comme version précédente, **Conserver les deux** ajoute le nouveau sous un autre nom.

Les fichiers que vous copiez par un autre moyen dans `files/<username>/`, dans le dossier de données, apparaissent aussi.

## Agir sur vos fichiers {#working-with-them}

Faites un clic droit sur un fichier ou un dossier, ou cliquez sur ses trois points, pour voir toutes les actions disponibles.

<Shot name="file-menu" alt="Le menu d'un dossier" />

| Touche | Action |
|---|---|
| Flèches, Entrée | Parcourir la liste, ouvrir |
| Espace | Sélectionner |
| Ctrl A | Tout sélectionner |
| Échap | Effacer la sélection |
| Ctrl C, Ctrl X, Ctrl V | Copier, couper et coller dans le dossier que vous ouvrez ensuite |
| Ctrl Z | Annuler la dernière action |
| Suppr | Mettre à la corbeille |
| Maj Suppr | Supprimer définitivement, après confirmation |
| Ctrl K | Rechercher |

Sur Mac, utilisez ⌘ à la place de Ctrl.

Une copie, ou un déplacement vers un autre disque, peut prendre un moment. Une barre indique où en est l'opération, et vous pouvez l'arrêter là : ce qui n'est pas encore fait reste à sa place. Elle continue si vous fermez la page ou l'application.

## Les consulter {#looking-at-them}

Les images, vidéos, musiques, PDF, fichiers texte, archives zip ainsi que les documents Word, Excel et PowerPoint s'ouvrent dans le navigateur. Ils s'affichent en lecture seule : pour modifier un document, téléchargez-le ou ouvrez-le via [WebDAV](/use/webdav).

Les modèles 3D s'ouvrent aussi (`.glb`, `.gltf`, `.obj`, `.stl`) : faites-les pivoter à la souris ou au doigt, zoomez et lancez leurs animations. Votre navigateur les affiche, ce qui ne charge pas votre serveur. Gardez les images d'un modèle dans le dossier où il les cherche. Un fichier `.blend` affiche l'aperçu que Blender a enregistré dedans.

Les fichiers ressemblent à des feuilles de papier dont la couleur dépend du type de fichier. Dans *Paramètres → Apparence*, vous choisissez ce qui apparaît sur les feuilles, des lettres (PDF, XLS) ou des symboles, ainsi que l'apparence de vos dossiers.

Une note Markdown (`.md`) s'affiche mise en forme, y compris une note rédigée dans Obsidian : ses images, tableaux, encadrés et liens vers d'autres notes fonctionnent.

## Les retrouver {#finding-them}

<Shot name="search" alt="Résultats de recherche par nom et dans le contenu des fichiers" />

La recherche porte sur les noms ainsi que sur le contenu des fichiers texte, Word, OpenDocument et des PDF contenant du texte. Une page numérisée ou une photo est une image : ses mots sont trouvés une fois que l'administrateur a activé [la lecture du texte dans les photos](/run/faces#text-in-photos). Les accents ne comptent pas : `cicek` trouve `çiçek`. Le serveur ne recherche jamais dans les fichiers du [coffre](/use/vault), car il ne peut pas les lire.

## Voir ce qui prend de la place {#where-the-room-goes}

**Stockage**, en bas du menu, affiche vos dossiers et fichiers les plus volumineux et vous aide à faire le tri. Ce que vous supprimez continue de compter tant que cela reste dans la corbeille.
