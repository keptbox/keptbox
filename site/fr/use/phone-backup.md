# Sauvegarde du téléphone

L'application Android envoie sur votre serveur vos photos, vos vidéos et tout dossier de votre choix, même lorsqu'elle est fermée.

<Shot phone name="phone-backup" alt="La page Sauvegarde de l'application" />

## L'activer {#turn-it-on}

1. Dans l'application, ouvrez *Paramètres → Sauvegarde*, appuyez sur **Photos et vidéos** et activez **Sauvegarder les nouvelles photos**.
2. Sous **Albums photo**, choisissez les albums du téléphone à envoyer. Ils peuvent aussi devenir des albums dans KeptBox. Un album vide est laissé de côté, sauf si vous activez **Créer aussi les albums vides**.
3. Autorisez l'application à **s'exécuter en arrière-plan** lorsqu'elle vous le demande. Beaucoup de téléphones arrêtent les applications pour économiser la batterie : les sauvegardes ne se font alors que lorsque l'application est ouverte.

Les photos sont envoyées peu après la prise de vue et attendent le Wi-Fi. Avec **Aussi en données mobiles**, elles partent aussi sans Wi-Fi, et les vidéos disposent alors de leur propre réglage.

L'application ne parcourt pas vos albums à chaque fois : elle demande au téléphone ce qui est nouveau, et n'envoie que cela. Si rien n'est nouveau, ouvrir l'application ne lance rien. Une fois par semaine, pendant que le téléphone charge, elle regarde chaque photo pour être sûre qu'aucune n'a été oubliée.

Une photo que vous modifiez sur le téléphone repart. Celle envoyée avant reste aussi sur votre serveur.

**Quelles photos envoyer** : toutes, celles que vous prenez à partir d'aujourd'hui, ou celles à partir d'une date que vous choisissez. Les plus anciennes restent uniquement sur le téléphone. Une photo que vous envoyez vous-même part toujours, quel que soit son âge.

**Dossiers sur le serveur** : tout va dans un dossier principal, comme *Photos*. À l'intérieur, vous pouvez avoir un dossier par album ou aucun, et des dossiers par année, par mois ou par jour. Vous choisissez aussi l'ordre : *Photos/Camera/2026* ou *Photos/2026/Camera*. La page montre à quoi cela ressemblera. Un album peut toujours avoir son propre dossier ailleurs.

Si vous changez cela plus tard, l'application demande si les photos déjà sur votre serveur doivent aussi être déplacées, et vous montre les dossiers tels qu'ils seront, avec le nombre de photos dans chacun. Rien n'est supprimé ni renvoyé, et ce qui est dans vos albums et vos favoris y reste. Si vous dites non, vous pourrez toujours le faire plus tard sur la même page.

Cela vaut aussi pour les photos venues d'Immich. L'album auquel une photo appartient est celui indiqué par votre téléphone s'il a la photo, ou sinon l'album KeptBox dans lequel elle se trouve. Une photo qui n'est dans aucun album reste dans le dossier de son année, et l'application indique combien il y en a.

**Albums photo** indiquent aussi quelle part de chaque album est sauvegardée. **Tout vérifier à nouveau** y cherche chaque photo sur votre serveur et envoie ce qui manque, ainsi que ce que vous y avez supprimé.

## Autres dossiers {#other-folders}

**Ajouter un dossier**, sur la page Sauvegarde, prend n'importe quel dossier du téléphone, comme celui des images WhatsApp. Chaque dossier a sa propre carte, et derrière elle ses propres réglages : destination (**Mes fichiers** ou le [coffre](/use/vault)), fréquence, envoi ou non via les données mobiles et nombre d'anciennes copies à conserver.

**Ce qui est envoyé** dépend de vous. Un nouveau dossier attend que vous quittiez sa page, pour que vous ayez le temps de choisir :

- **À partir de quelle date** : les fichiers modifiés pour la dernière fois avant cette date restent uniquement sur le téléphone.
- **Sous-dossiers** : désactivez ceux qui doivent rester, *Download* sans *Download/Telegram* par exemple. Un nouveau sous-dossier part aussi, tant que vous ne le désactivez pas.
- **Exclu** : fichiers cachés, types de fichiers, mots dans le nom, et fichiers plus grands ou plus petits qu'une certaine taille.

Exclure quelque chose ne supprime jamais ce qui est déjà sur votre serveur.

**Autre heure** donne à un dossier un second horaire, ou davantage : la semaine à 23 h 00 et le week-end à 10 h 00.

**Voir ce qui partirait** parcourt le dossier sans rien modifier. Cela indique combien de fichiers partiraient et quel volume cela représente, depuis quels sous-dossiers, et pourquoi le reste demeure sur le téléphone.

**Comparer depuis le début** sert quand quelque chose semble manquer sur votre serveur. Chaque fichier y est recherché, et ce qui manque est renvoyé, y compris ce que vous y avez supprimé. Ce qui s'y trouve déjà n'est pas envoyé deux fois.

Il en va de même pour un dossier sauvegardé dans le coffre. Ce que vous y supprimez ne revient pas tout seul. Appuyez sur **Comparer depuis le début**
pour le renvoyer. Si vous videz entièrement le coffre, tout est renvoyé automatiquement.

### Retirer du téléphone après l'envoi {#remove-from-the-phone-after-sending}

Pour les enregistrements d'écran, mémos vocaux ou téléchargements, un dossier peut se vider tout seul : **Supprimer après l'envoi**, après un jour, une semaine ou la durée que vous choisissez. C'est désactivé tant que vous ne l'activez pas, et Android vous demande de l'autoriser pour ce dossier.

Avant qu'un fichier parte, votre serveur relit sa propre copie et la compare à celle du téléphone. Seul ce qui est identique, et n'a été ni modifié ni envoyé récemment, quitte le téléphone. Ensuite, votre serveur détient l'unique copie : [sauvegardez aussi le serveur](/run/backups).
Si un nouveau fichier porte plus tard le nom d'un fichier parti, il se place à côté sous le nom *Recording 1 (2)* et jamais à sa place.

Vous ne pouvez pas activer cela pour un dossier qui va dans le coffre ou dans un dossier qu'une personne partage avec vous.

### Un nouveau téléphone {#a-new-phone}

Votre serveur garde les réglages de ces dossiers. Sur un nouveau téléphone, ou après avoir réinstallé l'application, la page Sauvegarde propose de les configurer comme avant. Android ne laisse aucune application entrer seule dans un dossier, vous ouvrez donc chacun une fois ; l'application commence au bon endroit. Cela se trouve aussi sous **Ajouter un dossier**. Les dossiers qui vont dans le coffre n'en font pas partie : le serveur n'en sait rien.

Un album ou un dossier peut aussi aller dans un dossier qu'une personne de votre serveur partage avec vous : touchez la destination et choisissez **Partagé avec moi**. S'il n'est plus partagé avec vous, cette partie attend et le signale.

## Pour tous {#for-all-of-them}

Ces réglages se trouvent sur la page Sauvegarde, sous les dossiers, et valent pour les photos et les dossiers confondus :

- **Limite mensuelle de données mobiles** : le volume que les sauvegardes peuvent envoyer via les données mobiles. Si un fichier devait dépasser cette limite, son envoi ne démarre pas et il attend le Wi-Fi. Choisissez un volume ou saisissez le vôtre, en Mo ou en Go.
- **Uniquement en charge** : tout attend le chargeur.
- **Batterie** : à 15 % ou moins, ou tant que l'économiseur de batterie du téléphone est activé, la sauvegarde se met en pause et reprend toute seule plus tard. Sur le chargeur, ou lorsque vous la lancez vous-même, elle s'exécute quand même.
- **Sauvegarde nocturne** : pour la première grande sauvegarde. L'écran devient sombre et reste allumé, plusieurs fichiers partent à la fois, et le matin elle dit ce qui est parti et ce qui ne l'est pas. Mettez le téléphone sur son chargeur.
- **Résumé hebdomadaire**, sous **Vitesse et notifications** : une fois par semaine, une notification indique ce qui a été sauvegardé et ce qui ne l'a pas été.

- **Bouton dans les paramètres rapides**, sous **Vitesse et notifications** : *Sauvegarder maintenant* à côté du Wi-Fi, quand vous déroulez l'écran vers le bas. Cela démarre sans ouvrir l'application.

**Tout sauvegarder maintenant**, sous vos dossiers, n'attend pas l'heure prévue. **Envois récents**, en bas de la page, liste ce qui a été envoyé en dernier.

## Libérer de l'espace {#free-up-space}

**Libérer de l'espace** affiche ce qui est sur le téléphone et aussi sur votre serveur, les plus volumineux d'abord. Choisissez ce qui peut partir et touchez la corbeille : cela quitte le téléphone aussitôt et définitivement, afin de libérer de la place, et reste sur votre serveur.
La liste se base sur ce que l'application a noté lorsqu'elle a envoyé chaque fichier, elle est donc là sans attente. La suppression ne se fie pas à cette note : le serveur relit sa propre copie et la compare octet par octet à celle du téléphone, juste avant que chaque fichier parte. Ce qui n'est pas identique reste sur le téléphone, et si le serveur est injoignable, rien n'est supprimé.

Les photos arrivées sur le serveur autrement, copiées depuis un ordinateur par exemple, ne sont pas encore dans la liste. **Les rechercher**, en dessous, les trouve.

::: warning
Après cela, votre serveur détient l'unique copie. Mettez d'abord en place une [sauvegarde du serveur](/run/backups).
:::

## Après la restauration du serveur à partir d'une sauvegarde {#after-the-server-was-put-back-from-a-backup}

L'application détecte si la sauvegarde restaurée date d'avant les derniers envois du téléphone ou si le serveur a été réinstallé à la même adresse.
Elle renvoie automatiquement les photos manquantes et les remet dans leurs albums. Les photos que vous aviez supprimées du serveur restent supprimées.
Pour un dossier entier, l'application renvoie tout ce qui manque sur le serveur, même ce que vous y aviez supprimé.

Les fichiers que vous gardez sur le téléphone avec **Garder hors ligne** y restent même s'ils ne sont plus sur le serveur. La page **Sur ce téléphone**
vous signale chacun de ces fichiers et vous demande confirmation avant de le supprimer. **Envoyer vers…** permet de le remettre sur le serveur.
Si votre serveur est définitivement perdu, enregistrez ces fichiers depuis cette page avant de vous déconnecter. Quand vous vous déconnectez, l'application vous demande confirmation avant de supprimer les copies gardées sur le téléphone.

## Si elle ne se lance pas {#if-it-does-not-run}

- **Est-elle en attente ?** La page Sauvegarde et **Tâches** (dans les paramètres) indiquent ce qu'elle attend, et combien de fichiers : le Wi-Fi, le chargeur, la batterie, que le téléphone refroidisse, ou quelque chose à réparer de votre côté, comme un serveur dont le disque est plein.
- **Le téléphone l'arrête-t-il ?** Ouvrez les paramètres de batterie de KeptBox dans les réglages du téléphone, et autorisez l'application à fonctionner en arrière-plan sans restriction.
- *Paramètres → Journaux* montre ce qui a été fait et à quel moment.
