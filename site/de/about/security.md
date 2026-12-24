# Datenschutz und Sicherheit

## Was deinen Server verlässt {#what-leaves-your-server}

Nichts über dich oder deine Dateien geht an das Projekt: keine Telemetrie, kein Konto, keine Werbung. Der Server selbst fragt nur Folgendes bei anderen an:

| Was | Wen | Abschalten |
|---|---|---|
| Ob eine neue Version da ist, einmal am Tag | GitHub | *Verwaltung → Server → Updates* oder `KEPT_UPDATE_URL=off` |
| Die Programme für Gesichter, Videos und PDFs, einmalig (nicht bei Docker) | GitHub und PyPI | `KEPT_HELPERS=off` |
| Die Gesichtsmodelle, einmalig | GitHub | `KEPT_FACES=off` |
| Die Modelle, die Text auf Fotos lesen, einmalig, nur wenn du das einschaltest | Hugging Face | Aus lassen: *Verwaltung → Fotos und Suche* |
| Sicherungen in eine Cloud oder Dateien importieren | Den Dienst, den du wählst | Nicht einrichten |

Dein Browser oder Telefon lädt die Bilder der [Karte](/use/photos#the-map) von OpenStreetMap und Satellitenbilder von Esri, nachdem du es erlaubt hast.

## Was schützt {#what-protects-it}

- Passwörter werden als Argon2id-Hashes gespeichert, und Durchprobieren wird verlangsamt. Es gibt [Passkeys und Zwei-Faktor-Anmeldung](/use/signing-in).
- Vor jedem Upgrade wird die Datenbank kopiert, und wenn eine Festplatte fehlt, hält KeptBox das niemals für gelöschte Dateien.
- Updates werden nur installiert, wenn sie mit dem Schlüssel des Projekts signiert sind.

## Wie es geprüft wird {#how-it-is-checked}

- **Durch Tests, alle vor jeder Änderung**: mehr als 1.600, für den Server, die Web-App und die Android-App. Code, der Dateien und Konten schützt, wird absichtlich kaputtgemacht, um zu prüfen, ob ein Test das bemerkt.
- **Durch Angriffe.** Anmeldung, Links, Uploads und der Tresor haben Tests, die versuchen, sie zu knacken, und schriftliche [Reviews](https://github.com/keptbox/keptbox/tree/main/docs/reviews).
- **Durch Benutzung**, jeden Tag, auf einem echten Heimserver und echten Telefonen.
- **Durch dich.** Der gesamte Code und die Gründe dahinter sind offen. Ein Audit durch eine externe Firma hat noch nicht stattgefunden, und es ist eines der Dinge, die [Support](https://github.com/keptbox/keptbox#support-keptbox) bezahlen wird.

## Was bei dir liegt {#what-is-up-to-you}

- **Normale Dateien sind auf der Festplatte des Servers nicht verschlüsselt.** Sie bleiben einfache Dateien, damit sie immer dir gehören. Wenn die Festplatte gestohlen werden könnte, verschlüssle sie, und bewahre die privatesten Dateien im [Tresor](/use/vault) auf.

Das [Bedrohungsmodell](https://github.com/keptbox/keptbox/blob/main/docs/threat-model.md) geht durch, wer einen Server angreifen könnte, was dem im Weg steht und wo nichts schützt.

## Wenn du einen Server betreibst {#if-you-run-a-server}

1. Stelle ihn nicht ohne HTTPS ins offene Internet. [Tailscale](/start/outside#tailscale-simplest-private) ist der einfachste sichere Weg.
2. Schalte die Zwei-Faktor-Anmeldung für den Administrator ein.
3. Bewahre eine [Sicherung](/run/backups) an einem anderen Ort auf.
4. [Aktualisiere](/run/updates), sobald ein Sicherheits-Update erscheint. KeptBox zeigt solche Updates oben auf jeder Seite an.

## Eine Schwachstelle gefunden? {#found-a-flaw}

Bitte eröffne kein öffentliches Issue. Nutze **Report a vulnerability** im [Security-Tab](https://github.com/keptbox/keptbox/security) des Repositorys. In [SECURITY.md](https://github.com/keptbox/keptbox/blob/main/SECURITY.md) steht, was dich erwartet.
