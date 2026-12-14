// The probe loads the plugins from their files, as Dolphin does: the marks (QPluginLoader, then
// KOverlayIconPlugin) and the menu (KPluginFactory, then KAbstractFileItemActionPlugin). On stdin, a line a
// request: a path asks the marks for it ("now<TAB>path<TAB>overlays", overlays joined by ","); "menu PATH"
// prints the menu's items ("menu<TAB>path<TAB>items", each "text" or "text (off)", joined by "|"); "press PATH
// N" presses the menu's Nth item (from 0, separators not counted); "quit" ends it. Each overlays change the
// marks tell Dolphin of is printed as "changed<TAB>path<TAB>overlays".
// Driven by server/internal/desktop's TestDolphinsPlugin, when KEPT_DOLPHIN_PLUGIN names the plugin.

#include <KAbstractFileItemActionPlugin>
#include <KFileItem>
#include <KFileItemListProperties>
#include <KOverlayIconPlugin>
#include <KPluginFactory>
#include <KPluginMetaData>

#include <QAction>
#include <QApplication>
#include <QMenu>
#include <QWidget>
#include <QPluginLoader>
#include <QSocketNotifier>
#include <QTextStream>
#include <QTimer>
#include <QUrl>
#include <cstdio>
#include <unistd.h>

int main(int argc, char **argv)
{
    QApplication app(argc, argv);
    if (argc != 3) {
        fprintf(stderr, "usage: keptbox-probe keptboxoverlay.so keptboxactions.so\n");
        return 2;
    }
    auto menuPlugin = KPluginFactory::instantiatePlugin<KAbstractFileItemActionPlugin>(KPluginMetaData(QString::fromLocal8Bit(argv[2])), &app);
    if (!menuPlugin) {
        fprintf(stderr, "not a file item action plugin: %s\n", qPrintable(menuPlugin.errorString));
        return 1;
    }
    QWidget window;
    auto menuOf = [&](const QString &path) -> QList<QAction *> {
        const KFileItemListProperties props(KFileItemList{KFileItem(QUrl::fromLocalFile(path))});
        const QList<QAction *> top = menuPlugin.plugin->actions(props, &window);
        QList<QAction *> out;
        for (QAction *a : top) {
            if (a->menu()) {
                for (QAction *b : a->menu()->actions()) {
                    if (!b->isSeparator()) {
                        out.append(b);
                    }
                }
            }
        }
        return out;
    };
    QPluginLoader loader(QString::fromLocal8Bit(argv[1]));
    auto *plugin = qobject_cast<KOverlayIconPlugin *>(loader.instance());
    if (!plugin) {
        fprintf(stderr, "not an overlay plugin: %s\n", qPrintable(loader.errorString()));
        return 1;
    }
    QTextStream out(stdout);
    QObject::connect(plugin, &KOverlayIconPlugin::overlaysChanged, [&out](const QUrl &url, const QStringList &overlays) {
        out << "changed\t" << url.toLocalFile() << '\t' << overlays.join(QLatin1Char(',')) << '\n';
        out.flush();
    });
    QSocketNotifier in(STDIN_FILENO, QSocketNotifier::Read);
    QByteArray buffer;
    QObject::connect(&in, &QSocketNotifier::activated, [&] {
        char chunk[4096];
        const ssize_t n = read(STDIN_FILENO, chunk, sizeof chunk);
        if (n <= 0) {
            app.quit();
            return;
        }
        buffer.append(chunk, n);
        int nl;
        while ((nl = buffer.indexOf('\n')) >= 0) {
            const QString line = QString::fromUtf8(buffer.left(nl));
            buffer.remove(0, nl + 1);
            if (line == QLatin1String("quit")) {
                app.quit();
            } else if (line.startsWith(QLatin1String("menu "))) {
                const QString path = line.mid(5);
                QStringList said;
                for (QAction *a : menuOf(path)) {
                    said.append(a->text() + (a->isEnabled() ? QString() : QStringLiteral(" (off)")));
                }
                out << "menu\t" << path << '\t' << said.join(QLatin1Char('|')) << '\n';
                out.flush();
            } else if (line.startsWith(QLatin1String("press "))) {
                const int space = line.lastIndexOf(QLatin1Char(' '));
                const QString path = line.mid(6, space - 6);
                const QList<QAction *> items = menuOf(path);
                const int n = line.mid(space + 1).toInt();
                if (n >= 0 && n < items.size()) {
                    items[n]->trigger();
                }
                out << "pressed\t" << path << '\t' << n << '\n';
                out.flush();
            } else {
                const QStringList now = plugin->getOverlays(QUrl::fromLocalFile(line));
                out << "now\t" << line << '\t' << now.join(QLatin1Char(',')) << '\n';
                out.flush();
            }
        }
    });
    return app.exec();
}
