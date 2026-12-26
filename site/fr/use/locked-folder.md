# Le dossier verrouillé

Le dossier verrouillé est destiné aux photos et vidéos que vous ne voulez pas que quiconque tombe dessus en regardant autre chose
sur votre téléphone. Ce qu'il contient n'apparaît nulle part ailleurs dans KeptBox : ni dans Photos, ni dans la recherche, ni
dans les albums.

C'est un verrou, pas un chiffrement. La personne qui gère le serveur peut lire ces fichiers, comme elle peut lire les autres.
Pour ce que personne d'autre ne doit jamais lire, il y a [le coffre](/use/vault).

## Y mettre quelque chose {#put-something-in}

- **Dans le dossier verrouillé lui-même :** appuyez sur **+** en haut et choisissez. Sur le téléphone, ils viennent de sa propre galerie, de KeptBox ou d'un album de l'un ou de l'autre ; dans le navigateur, de KeptBox.
- **Sur le téléphone :** sélectionnez des photos ou des vidéos, ouvrez **⋮** et choisissez **Déplacer vers le dossier verrouillé**.
  C'est aussi dans le menu d'une seule photo ou d'un seul fichier.
- **Dans le navigateur :** sélectionnez-les dans **Photos** ou dans **Mes fichiers** et choisissez la même chose.

Vous devez d'abord confirmer, car plus se passe qu'un simple déplacement :

- Elles quittent leurs albums, et les liens vers elles cessent de fonctionner. Rien de cela ne revient quand vous les en sortez à
  nouveau.
- Vos autres appareils synchronisés suppriment leurs copies.
- Sur le téléphone, les copies dans sa galerie sont supprimées définitivement. Android vous demande de l'autoriser. KeptBox
  s'assure d'abord que le serveur détient exactement le même fichier ; si ce n'est pas possible, la copie reste et vous êtes
  prévenu.
- Les photos et vidéos qui ne sont que sur ce téléphone ne sont pas envoyées. KeptBox les déplace dans son propre stockage sur le
  téléphone, que ni la galerie ni aucune autre application ne peut voir. Cela ne nécessite aucune connexion, et vous n'avez pas à
  attendre : elles quittent l'écran tout de suite. Tant qu'Android ne vous l'a pas demandé, elles sont encore dans la galerie du
  téléphone.

Si vous avez une autre copie de la même photo dans un autre dossier, celle-ci n'est pas verrouillée.

## L'ouvrir {#open-it}

- **Sur le téléphone :** l'icône de dossier avec un cadenas en haut de **Photos**, ou **Dossier verrouillé** dans les paramètres,
  sous Sécurité. La première fois, il demande le mot de passe de votre compte, puis votre empreinte ou le code PIN du téléphone
  l'ouvre. Un téléphone sans verrouillage d'écran ne peut pas l'ouvrir.
- **Dans le navigateur :** **Dossier verrouillé** dans le menu, sous **Photos**, avec le mot de passe de votre compte.

Il se ferme lorsque vous le quittez, une minute après avoir quitté l'application, et après environ dix minutes sans rien faire. Les
captures d'écran sont désactivées tant qu'il est ouvert, et ce qui est sur votre serveur n'est pas conservé sur le téléphone.

Une vidéo qui s'y trouve continue lorsque vous quittez l'application, dans une petite fenêtre ou avec le son seulement. Si vous
ne voulez pas cela, désactivez cette option dans le menu propre à la vidéo ; le réglage de vos autres vidéos ne compte pas ici.

## Sauvegarder ce qui n'est que sur votre téléphone {#back-up-what-is-only-on-your-phone}

La marque dans le coin de chaque photo indique où elle se trouve : un nuage barré signifie uniquement sur ce téléphone, un nuage
signifie dans KeptBox, et une flèche signifie en route vers là-bas.

**Ce qui n'est que sur ce téléphone est perdu si vous retirez KeptBox du téléphone, effacez ses données ou perdez le téléphone.**
Pour l'avoir aussi sur votre serveur, sélectionnez-le et choisissez **Sauvegarder**, ou touchez le nuage en haut du dossier pour
tout à la fois. Cela va directement dans le dossier verrouillé de votre serveur, où personne ne le voit non plus. La copie sur le
téléphone part une fois que le serveur détient exactement le même fichier et que vous avez quitté le dossier.

Sans connexion, le dossier verrouillé s'ouvre encore avec le verrou du téléphone, et montre ce qui est sur ce téléphone. Ce qui est
sur votre serveur s'y ajoute tout seul dès qu'il est joignable. Si vous vous déconnectez, les photos sur le téléphone y restent et
réapparaissent quand vous vous connectez avec le même compte.

## Avant de supprimer l'application {#before-you-remove-the-app}

Ouvrez **Paramètres** et choisissez **Avant de supprimer l'application**, en bas. Cela montre ce qui n'est que sur ce téléphone et
serait supprimé avec l'application. Vous pouvez le sauvegarder sur votre serveur, ou le remettre dans la galerie du téléphone, sans
connexion. Quand il ne reste rien, il vous est indiqué que vous pouvez supprimer l'application. Une nouvelle version installée
par-dessus l'ancienne ne supprime rien.

## En sortir ou supprimer {#take-it-out-or-delete-it}

Sélectionnez ce que vous voulez et choisissez **Retirer du dossier verrouillé** : chaque élément retourne dans le dossier où il se
trouvait, et ce qui n'est que sur ce téléphone retourne dans la galerie du téléphone. **Ce que vous supprimez là disparaît.** Cela ne va pas à la corbeille, où ce serait vu.

## Bon à savoir {#good-to-know}

- Les sauvegardes de votre serveur contiennent aussi ces fichiers, dans un dossier nommé « Locked folder ». Ce qui n'est que sur
  votre téléphone n'y est pas.
- Les fichiers sur [des disques connectés](/run/disks) et les fichiers que d'autres personnes ont partagés avec vous ne peuvent pas
  être verrouillés.
- Si un ordinateur garde le dossier où ils étaient, leurs copies là-bas vont dans la corbeille de cet ordinateur (`.keptbox/trash` dans le dossier). Le programme demande s'il faut les supprimer. Elles ne sont pas supprimées toutes seules, et chacune seulement si votre serveur a encore exactement le même fichier.
- La vue d'ensemble du stockage indique la place que prend le dossier verrouillé.
