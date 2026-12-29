# L'application Android

<Shot phone name="phone-home" alt="Accueil de l'application : espace libre, dernières photos et derniers fichiers" />

## L'installer {#install-it}

L'application nécessite Android 7.0 ou version ultérieure.

<p class="buttons">
<a class="kb-button big brand" href="https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk">Télécharger pour Android</a>
</p>

Ouvrez le fichier sur votre téléphone. Android vous demande une seule fois d'autoriser l'installation depuis votre navigateur : acceptez. Sur un ordinateur, [scannez le code](/download) avec votre téléphone.

[Obtainium](https://github.com/ImranR98/Obtainium) peut également l'installer et la tenir à jour. L'application vous prévient aussi elle-même lorsqu'une nouvelle version est disponible.

## Se connecter {#sign-in}

Saisissez l'adresse de votre serveur, votre nom d'utilisateur et votre mot de passe. L'adresse est celle que vous ouvrez dans un navigateur, avec
`https://` si vous l'avez configuré. Si l'adresse n'est pas chiffrée, l'application vous avertit : c'est sans souci chez vous, mais pas à l'extérieur.

## À la maison et à l'extérieur {#at-home-and-away}

À la maison, le téléphone peut joindre le serveur directement, ce qui est bien plus rapide. En haut de *Paramètres*, vous pouvez indiquer les deux
adresses : celle de la maison, par exemple `http://192.168.1.20:8080`, et celle de l'extérieur. Avec *Automatique*, l'application
utilise l'adresse de la maison dès qu'elle le peut. Avant cela, le serveur sur place doit prouver qu'il s'agit bien du vôtre, afin que l'application ne se
connecte pas à la machine d'un inconnu sur un autre réseau.

Si votre serveur n'est accessible que via [Tailscale](https://tailscale.com), activez l'option **Activer Tailscale si nécessaire** sur cette même page.
Si le serveur ne répond pas à l'ouverture de KeptBox, l'application demande à Tailscale de se connecter et reprend automatiquement dès que la connexion est établie.
Elle ne désactive jamais Tailscale. Pour que cela fonctionne, l'application Tailscale doit être installée sur votre téléphone.

## Et aussi dans l'application {#more-in-the-app}

- **Sur ce téléphone** (*Paramètres*) : les fichiers gardés sur le téléphone, accessibles hors ligne.
- **Verrouiller l'application** (*Paramètres → Sécurité*) : demande votre empreinte ou le verrouillage d'écran à l'ouverture.
- **Page de démarrage** (*Paramètres → Apparence*) : choisissez ce qui s'affiche à l'ouverture de l'application. Accueil, Mes fichiers, toutes les photos et vidéos,
  les photos seules, les vidéos seules, les albums ou la musique. Dans la barre, un point sur Accueil indique que quelque chose vous y attend.
- **Style** et **Accueil** (*Paramètres → Apparence*) : l'apparence de l'application, avec un choix d'icônes pour vos fichiers (lettres ou symboles), et ce qu'affiche la page Accueil.
- **Journaux** (*Paramètres*) : ce que l'application a fait, si une sauvegarde ou un envoi ne se passe pas comme prévu.
