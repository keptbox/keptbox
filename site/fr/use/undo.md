# Annuler une erreur

## La corbeille {#the-trash}

Ce que vous supprimez va dans la **Corbeille** et y reste 30 jours. Récupérez-le avec **Restaurer**. Les suppressions faites via [WebDAV](/use/webdav) y vont aussi. Seul le [coffre](/use/vault) n'a pas de corbeille.

## Anciennes versions {#old-versions}

Lorsqu'un fichier est remplacé, l'ancien est conservé. Faites un clic droit sur le fichier et choisissez **Historique des versions…** pour consulter une version antérieure, la télécharger ou la restaurer. Les versions sont conservées pendant 90 jours, et les trois plus récentes de chaque fichier tant que celui-ci existe.

Votre administrateur peut modifier [la durée de conservation](/run/settings) de la corbeille et des versions.

## Remonter le temps {#rewind}

**Retour dans le temps** affiche vos fichiers tels qu'ils étaient à un moment de votre choix. Il se trouve dans le menu à gauche ; dans l'application, il est dans **Paramètres**.
Pour un seul dossier, ouvrez le menu ⋮ du dossier et choisissez **Revenir à une date…** : le calendrier marque alors les jours où quelque chose a changé dans ce dossier.

<Shot name="rewind" alt="Mes fichiers tels qu'ils étaient un soir précédent" />

Ouvrez un dossier, consultez les fichiers tels qu'ils étaient et récupérez-en un. Ou cliquez sur **Remettre comme à ce moment-là** pour tout le dossier. KeptBox vous montre d'abord ce qui va changer, et l'opération peut elle-même être annulée : ce qui est remplacé est conservé comme version précédente, et ce qui est plus récent va à la corbeille.

C'est la solution si un programme a modifié ou chiffré des milliers de fichiers.

Ses limites :

- Les fichiers modifiés directement sur le disque du serveur n'ont pas de versions. Ils sont listés et laissés tels quels.
- Les fichiers déplacés ou renommés restent là où ils se trouvent actuellement.
- On ne peut pas remonter plus loin que ne le permettent les versions et la corbeille.
- Ramener tout *Mes fichiers* en arrière laisse le coffre et les disques ajoutés tels quels. Ramenez un disque, ou un dossier dessus, séparément.

::: warning Ce n'est pas une sauvegarde
Tout cela se trouve sur le même disque que vos fichiers. Contre un disque en panne ou un serveur volé, il vous faut une [sauvegarde](/run/backups).
:::

## Quand beaucoup de fichiers changent d'un coup {#when-many-files-change-at-once}

Si un programme modifie ou supprime beaucoup de fichiers en peu de temps, KeptBox le signale en haut de chaque page et dans l'application. Un programme, ici, c'est le client de bureau sur un ordinateur, quelque chose connecté par WebDAV, un lien public, un membre d'un dossier partagé, ou quelque chose qui travaille directement sur le disque. Ce que vous faites vous-même dans le navigateur ou l'application n'est pas compté.

- **C'était moi** fait disparaître l'avertissement.
- **Les récupérer** dit d'abord combien de fichiers seraient récupérés, puis le fait. Seuls les fichiers dont parle l'avertissement sont touchés.

Si ce n'était pas vous, arrêtez d'abord ce qui l'a fait : éteignez cet ordinateur, ou déconnectez-le sous *Paramètres → Appareils*.
