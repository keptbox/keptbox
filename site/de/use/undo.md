# Fehler rückgängig machen

## Der Papierkorb {#the-trash}

Was du löschst, landet im **Papierkorb** und bleibt dort 30 Tage lang. Mit **Wiederherstellen** holst du es zurück. Auch was du über
[WebDAV](/use/webdav) löschst, landet dort. Nur im [Tresor](/use/vault) gibt es keinen Papierkorb.

## Alte Versionen {#old-versions}

Wird eine Datei ersetzt, bleibt die alte erhalten. Klicke mit der rechten Maustaste auf die Datei und wähle **Versionsverlauf…**, um eine
frühere Version anzusehen, herunterzuladen oder wiederherzustellen. Versionen werden 90 Tage lang aufbewahrt, und die drei neuesten jeder Datei so lange, wie es die Datei gibt.

Dein Administrator kann ändern, [wie lange](/run/settings) beides aufbewahrt wird.

## Zurückspulen {#rewind}

**Zurückspulen** zeigt deine Dateien so, wie sie zu einem Zeitpunkt deiner Wahl aussahen. Es steht im Menü links; in der App findest du es unter **Einstellungen**.
Für einen einzelnen Ordner öffne das ⋮-Menü des Ordners und wähle **Zu einem Datum zurückkehren…**: Der Kalender markiert dann die Tage, an denen sich in diesem Ordner etwas geändert hat.

<Shot name="rewind" alt="Meine Dateien, wie sie an einem früheren Abend aussahen" />

Öffne dort einen Ordner, schau dir die Dateien von damals an und hole eine einzelne zurück. Oder klicke für den ganzen
Ordner auf **Zustand von damals wiederherstellen**. Zuerst zeigt KeptBox, was sich ändern würde, und auch das lässt sich wieder rückgängig machen: Was ersetzt wird, bleibt als Version erhalten, und
alles Neuere wandert in den Papierkorb.

Das ist der Weg zurück, wenn ein Programm Tausende Dateien verändert oder verschlüsselt hat.

Alles kann es nicht:

- Dateien, die direkt auf der Festplatte des Servers geändert wurden, haben keine Versionen. Sie werden aufgelistet und bleiben unberührt.
- Verschobene und umbenannte Dateien bleiben an ihrem aktuellen Ort.
- Es geht nur so weit zurück, wie die Versionen und der Papierkorb reichen.
- Wenn du ganz *Meine Dateien* zurücksetzt, bleiben der Tresor und alle hinzugefügten Festplatten unberührt. Setze eine Festplatte oder einen Ordner darauf einzeln zurück.

::: warning Keine Sicherung
All das liegt auf derselben Festplatte wie deine Dateien. Gegen eine defekte Festplatte oder einen gestohlenen Server brauchst du eine [Sicherung](/run/backups).
:::

## Wenn viele Dateien auf einmal wechseln {#when-many-files-change-at-once}

Wenn ein Programm in kurzer Zeit viele Dateien ändert oder löscht, sagt KeptBox das oben auf jeder Seite und in der App. Ein Programm ist hier
der Desktop-Client auf einem Computer, etwas, das über WebDAV verbunden ist, ein öffentlicher Link, ein Mitglied eines geteilten Ordners oder etwas, das
auf der Festplatte selbst arbeitet. Was du selbst im Browser oder in der App tust, zählt nicht.

- **Das war ich** nimmt die Warnung weg.
- **Sie zurückholen** sagt zuerst, wie viele Dateien zurückkämen, und macht es dann. Nur die Dateien, von denen die Warnung spricht, werden angefasst.

Wenn du es nicht warst, stoppe zuerst, was es verursacht hat: Schalte diesen Computer aus oder melde ihn unter *Einstellungen → Geräte* ab.
