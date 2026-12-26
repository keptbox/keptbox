# Partage

Faites un clic droit sur un fichier ou un dossier et choisissez **Partager un lien…**. La fenêtre propose les deux options : créer un lien pour n'importe qui, ou partager avec des personnes qui ont un compte sur votre serveur.

<Shot name="share" alt="Partage d'un dossier : un lien, ou une personne de ce serveur" />

## Avec un lien {#with-a-link}

Toute personne disposant du lien peut l'ouvrir, sans avoir de compte. Vous pouvez le limiter :

- **Voir et télécharger**, ou **Envoi uniquement** : une boîte de dépôt où les personnes peuvent ajouter des fichiers sans rien voir du contenu ;
- une **date de fin** ;
- un **mot de passe**, à transmettre par un autre moyen que le lien ;
- une **limite de téléchargements** ou une limite sur la taille totale des fichiers envoyés. Ces fichiers prennent de la place dans votre espace de stockage ;
- les **types de fichiers** que les personnes peuvent envoyer : photos et vidéos, musique, documents, PDF uniquement ou fichiers dont vous précisez les extensions, par exemple zip et stl.

Si vous modifiez ces options par la suite, l'adresse reste la même. Si vous désactivez le lien, il cesse aussitôt de fonctionner. **Liens partagés**, dans le menu, regroupe tous les vôtres, et combien de fois chacun a été ouvert. Vos propres visites ne comptent pas, et rien n'est conservé sur qui est venu.

Quand des fichiers arrivent par un lien **Envoi uniquement**, KeptBox vous prévient : en haut de la page sur le web, sur l'accueil de l'application et dans une notification. **Ouvrir** vous mène au dossier.

Les personnes à qui vous envoyez un lien doivent pouvoir joindre votre serveur. S'il n'est accessible que sur votre réseau local ou via Tailscale, elles ne le pourront pas : consultez [Accéder depuis l'extérieur](/start/outside).

### Fichiers envoyés par des inconnus {#files-from-people-you-do-not-know}

KeptBox conserve les fichiers envoyés sans jamais les exécuter. Si vous demandez un PDF, KeptBox vérifie aussi le contenu du fichier.
Il refuse les archives et les programmes dont on a simplement remplacé l'extension par .pdf. KeptBox n'est toutefois pas un antivirus.
Ouvrez un fichier reçu d'un inconnu avec autant de prudence qu'une pièce jointe à un e-mail.

## Avec des personnes de votre serveur {#with-people-on-your-server}

Saisissez un nom et cliquez sur **Partager**. Pour un fichier, elles peuvent le consulter et le télécharger. Pour un dossier, vous choisissez aussi si elles peuvent **ajouter**, **modifier** ou **supprimer**. Elles retrouvent le partage dans **Partagé avec moi**. Ce qu'elles suppriment va dans votre corbeille, pas dans la leur, afin que vous puissiez le récupérer. Les fichiers qu'elles ajoutent prennent de la place dans votre espace de stockage, pas dans le leur.

Dans l'application, **+** met directement des éléments dans un dossier ou un album qu'une personne partage avec vous, y compris une nouvelle photo prise avec l'appareil photo : choisissez la destination en haut de son menu.

## Albums {#albums}

Pour partager des photos sans partager tout un dossier, partagez un [album](/use/photos#albums).

## Fichiers du coffre {#files-in-the-vault}

Un lien vers un fichier du [coffre](/use/vault) transporte la clé dans la partie de l'adresse qui suit le `#`, que les navigateurs n'envoient jamais au serveur. Quiconque dispose du lien complet peut ouvrir le fichier.
