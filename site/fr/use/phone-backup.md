# Sauvegarde du téléphone

L'application Android envoie sur votre serveur vos photos, vos vidéos et tout dossier de votre choix, même lorsqu'elle est fermée.

<Shot phone name="phone-backup" alt="La page Sauvegarde de l'application" />

## L'activer {#turn-it-on}

1. Dans l'application, ouvrez *Paramètres → Sauvegarde*, appuyez sur **Photos et vidéos** et activez **Sauvegarder les nouvelles photos**.
2. Sous **Albums photo**, choisissez les albums du téléphone à envoyer. Ils peuvent aussi devenir des albums dans KeptBox.
3. Autorisez l'application à **s'exécuter en arrière-plan** lorsqu'elle vous le demande. Beaucoup de téléphones arrêtent les applications pour économiser la batterie : les sauvegardes ne se font alors que lorsque l'application est ouverte.

Les photos sont envoyées peu après la prise de vue et attendent le Wi-Fi. Avec **Aussi en données mobiles**, elles partent aussi sans Wi-Fi, et les vidéos disposent alors de leur propre réglage.

## Autres dossiers {#other-folders}

**Ajouter un dossier**, sur la page Sauvegarde, prend n'importe quel dossier du téléphone, comme celui des images WhatsApp. Chaque dossier a sa propre carte, et derrière elle ses propres réglages : destination (**Mes fichiers** ou le [coffre](/use/vault)), fréquence, envoi ou non via les données mobiles et nombre d'anciennes copies à conserver.

## Pour tous {#for-all-of-them}

Ces réglages se trouvent sur la page Sauvegarde, sous les dossiers, et valent pour les photos et les dossiers confondus :

- **Limite mensuelle de données mobiles** : le volume que les sauvegardes peuvent envoyer via les données mobiles. Si un fichier devait dépasser cette limite, son envoi ne démarre pas et il attend le Wi-Fi. Choisissez un volume ou saisissez le vôtre, en Mo ou en Go.
- **Uniquement en charge** : tout attend le chargeur.

**Tout sauvegarder maintenant**, sous vos dossiers, n'attend pas l'heure prévue. **Envois récents**, en bas de la page, liste ce qui a été envoyé en dernier.

## Libérer de l'espace {#free-up-space}

**Libérer de l'espace** liste les fichiers présents à la fois sur votre téléphone et sur votre serveur, puis les supprime du téléphone si vous le demandez. La vérification ne se base pas sur les noms : le serveur relit sa propre copie et la compare octet par octet à celle du téléphone, une première fois pour établir la liste, puis de nouveau juste avant la suppression. Si le serveur est injoignable, rien n'est supprimé.

::: warning
Après cela, votre serveur détient l'unique copie. Mettez d'abord en place une [sauvegarde du serveur](/run/backups).
:::

## Si elle ne se lance pas {#if-it-does-not-run}

- **Est-elle en attente ?** La page Sauvegarde indique ce qu'elle attend : le Wi-Fi, le chargeur ou que le téléphone refroidisse.
- **Le téléphone l'arrête-t-il ?** Ouvrez les paramètres de batterie de KeptBox dans les réglages du téléphone, et autorisez l'application à fonctionner en arrière-plan sans restriction.
- *Paramètres → Journaux* montre ce qui a été fait et à quel moment.
