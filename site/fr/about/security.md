# Confidentialité et sécurité

## Ce qui quitte votre serveur {#what-leaves-your-server}

Rien sur vous ni sur vos fichiers n'est envoyé au projet : pas de télémétrie, pas de compte, pas de pub. Le serveur lui-même ne contacte d'autres services que pour ceci :

| Quoi | Auprès de qui | Pour le désactiver |
|---|---|---|
| Vérifier s'il existe une nouvelle version, une fois par jour | GitHub | *Administration → Serveur → Mises à jour*, ou `KEPT_UPDATE_URL=off` |
| Les programmes pour les visages, les vidéos et les PDF, une seule fois (pas avec Docker) | GitHub et PyPI | `KEPT_HELPERS=off` |
| Les modèles pour les visages, une seule fois | GitHub | `KEPT_FACES=off` |
| Les modèles qui lisent le texte dans les photos, une seule fois, uniquement si vous l'activez | Hugging Face | Ne pas l'activer : *Administration → Photos et recherche* |
| Sauvegardes vers un cloud ou importation de fichiers | Le service de votre choix | Ne pas le configurer |

Votre navigateur ou votre téléphone récupère les images de la [carte](/use/photos#the-map) depuis OpenStreetMap, et les images satellite depuis Esri, une fois que
vous l'avez autorisé.

## Ce qui le protège {#what-protects-it}

- Les mots de passe sont stockés sous forme d'empreintes Argon2id, et les tentatives répétées sont ralenties. Les [clés d'accès et la connexion à deux facteurs](/use/signing-in) sont prises en charge.
- Si vous n'utilisez pas HTTPS sur votre réseau domestique, l'application sur votre téléphone et le programme sur votre ordinateur vérifient qu'il s'agit bien de votre serveur avant tout envoi. Sur un autre réseau Wi-Fi, l'appareil d'un inconnu peut avoir
  la même adresse que votre serveur chez vous.
- La base de données est copiée avant chaque mise à niveau, et un disque manquant n'est jamais pris pour des fichiers supprimés.
- Les mises à jour ne sont installées que si elles sont signées avec la clé du projet.

## Comment on le vérifie {#how-it-is-checked}

- **Par les tests, tous exécutés avant chaque changement** : plus de 3 800, pour le serveur, l'application web et l'application Android. Le code qui protège les fichiers et les comptes est volontairement cassé, afin de vérifier
  qu'un test le détecte.
- **En l'attaquant.** La connexion, les liens, les téléversements et le coffre ont des tests qui essaient de les casser, et des [revues](https://github.com/keptbox/keptbox/tree/main/docs/reviews) écrites.
- **En l'utilisant**, tous les jours, sur un vrai serveur domestique et de vrais téléphones.
- **Par vous.** Tout le code est public, tout comme [les raisons de chaque décision](https://github.com/keptbox/keptbox/tree/main/docs/adr).

## Ce qui dépend de vous {#what-is-up-to-you}

- **Les fichiers ordinaires ne sont pas chiffrés sur le disque du serveur.** Ils restent de simples fichiers, afin qu'ils soient toujours à vous. Si le disque risque d'être volé, chiffrez-le, et gardez les fichiers les plus privés dans le [coffre](/use/vault).

Le [modèle de menaces](https://github.com/keptbox/keptbox/blob/main/docs/threat-model.md) détaille qui pourrait attaquer un serveur, ce qui lui barre la route et où rien ne l'arrête.

## Si vous hébergez un serveur {#if-you-run-a-server}

1. Ne l'exposez pas sur Internet sans HTTPS. [Tailscale](/start/outside#tailscale-simplest-private) est la solution sûre la plus simple.
2. Activez la connexion à deux facteurs pour l'administrateur.
3. Gardez une [sauvegarde](/run/backups) à un autre endroit.
4. [Mettez à jour](/run/updates) dès qu'un correctif de sécurité sort. KeptBox les signale en haut de chaque page.

## Vous avez trouvé une faille ? {#found-a-flaw}

Merci de ne pas ouvrir de ticket public. Utilisez **Report a vulnerability** dans l'[onglet Security](https://github.com/keptbox/keptbox/security) du dépôt.
[SECURITY.md](https://github.com/keptbox/keptbox/blob/main/SECURITY.md) indique à quoi vous attendre.
