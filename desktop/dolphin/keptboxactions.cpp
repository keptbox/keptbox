// KeptBox's menu in Dolphin (K1817, ADR 0046): right-click a file or folder in a kept folder for a KeptBox
// submenu: what it is (kept, going, ...), open it on the web, share it, its versions, sync now. Outside the
// kept folders, or with no program running, there is no menu. The program does the work: this asks it on
// its socket ($XDG_RUNTIME_DIR/keptbox/desktop.sock), and waits at most a moment for it.

#include <KAbstractFileItemActionPlugin>
#include <KFileItem>
#include <KFileItemListProperties>
#include <KPluginFactory>

#include <QAction>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLocale>
#include <QLocalSocket>
#include <QMenu>
#include <QStandardPaths>

namespace
{

// The texts, in English and Turkish (the program's two languages for now).
QString tr_(const char *en)
{
    static const bool turkish = QLocale().language() == QLocale::Turkish;
    if (!turkish) {
        return QString::fromUtf8(en);
    }
    static const QHash<QString, QString> tr{
        {QStringLiteral("Kept on the server"), QStringLiteral("Sunucuda yedekli")},
        {QStringLiteral("Not on the server yet"), QStringLiteral("Henüz sunucuda değil")},
        {QStringLiteral("Waiting: the sync is paused"), QStringLiteral("Bekliyor: eşitleme duraklatıldı")},
        {QStringLiteral("A conflict copy: both versions kept"), QStringLiteral("Çakışma kopyası: iki sürüm de saklandı")},
        {QStringLiteral("Cannot be kept: a link, or a name the server refuses"),
         QStringLiteral("Yedeklenemiyor: bağlantı ya da sunucunun kabul etmediği bir ad")},
        {QStringLiteral("Open on the web"), QStringLiteral("Web'de aç")},
        {QStringLiteral("Share…"), QStringLiteral("Paylaş…")},
        {QStringLiteral("Version history…"), QStringLiteral("Sürüm geçmişi…")},
        {QStringLiteral("Online only"), QStringLiteral("Yalnızca çevrimiçi")},
        {QStringLiteral("Some files are online only"), QStringLiteral("Bazı dosyalar yalnızca çevrimiçi")},
        {QStringLiteral("Keep on this device"), QStringLiteral("Bu cihazda tut")},
        {QStringLiteral("Free up space"), QStringLiteral("Yer aç")},
        {QStringLiteral("Sync now"), QStringLiteral("Şimdi eşitle")},
    };
    const QString key = QString::fromUtf8(en);
    return tr.value(key, key);
}

QString socketPath()
{
    const QString run = QStandardPaths::writableLocation(QStandardPaths::RuntimeLocation);
    return run.isEmpty() ? QString() : run + QStringLiteral("/keptbox/desktop.sock");
}

// talk sends q to the program and returns the first answer whose op is want, or nothing after a moment.
QJsonObject talk(QLocalSocket &s, const QJsonObject &q, const QString &want, QJsonArray *folders = nullptr)
{
    s.write(QJsonDocument(q).toJson(QJsonDocument::Compact) + '\n');
    s.flush();
    for (int i = 0; i < 20; ++i) {
        while (s.canReadLine()) {
            const QJsonObject m = QJsonDocument::fromJson(s.readLine()).object();
            const QString op = m.value(QStringLiteral("op")).toString();
            if (op == QLatin1String("folders") && folders) {
                *folders = m.value(QStringLiteral("folders")).toArray();
            }
            if (op == want || op == QLatin1String("error")) {
                return m;
            }
        }
        if (!s.waitForReadyRead(25)) {
            if (s.state() != QLocalSocket::ConnectedState) {
                break;
            }
        }
    }
    return {};
}

// tell asks the program to do op for path, and does not wait for it.
void tell(const QString &op, const QString &path, const QString &see)
{
    QLocalSocket s;
    s.connectToServer(socketPath());
    if (!s.waitForConnected(300)) {
        return;
    }
    QJsonObject q{{QStringLiteral("op"), op}};
    if (!path.isEmpty()) {
        q.insert(QStringLiteral("path"), path);
        q.insert(QStringLiteral("see"), see);
    }
    talk(s, q, QStringLiteral("ok"));
}

} // namespace

class KeptBoxActions : public KAbstractFileItemActionPlugin
{
    Q_OBJECT

public:
    KeptBoxActions(QObject *parent, const QVariantList &)
        : KAbstractFileItemActionPlugin(parent)
    {
    }

    QList<QAction *> actions(const KFileItemListProperties &props, QWidget *parent) override
    {
        const KFileItemList items = props.items();
        if (items.size() != 1 || !items.first().isLocalFile()) {
            return {};
        }
        const QString path = items.first().localPath();
        const bool dir = items.first().isDir();
        QLocalSocket s;
        s.connectToServer(socketPath());
        if (!s.waitForConnected(200)) {
            return {}; // no program: no menu
        }
        QJsonArray folders;
        const QJsonObject m = talk(s, {{QStringLiteral("op"), QStringLiteral("mark")}, {QStringLiteral("path"), path}}, QStringLiteral("mark"), &folders);
        const QString mark = m.value(QStringLiteral("mark")).toString();
        if (mark.isEmpty()) {
            return {}; // outside the kept folders, or never kept
        }
        bool top = false;
        for (const auto &f : std::as_const(folders)) {
            top = top || f.toString() == path;
        }

        auto *menu = new QMenu(parent);
        auto *sub = new QAction(QIcon::fromTheme(QStringLiteral("folder-cloud"), QIcon::fromTheme(QStringLiteral("folder"))), QStringLiteral("KeptBox"), parent);
        sub->setMenu(menu);
        QString state;
        QString icon;
        if (mark == QLatin1String("online")) {
            state = dir ? tr_("Some files are online only") : tr_("Online only");
            icon = QStringLiteral("folder-cloud");
        } else if (mark == QLatin1String("kept")) {
            state = tr_("Kept on the server"), icon = QStringLiteral("emblem-success");
        } else if (mark == QLatin1String("going")) {
            state = tr_("Not on the server yet"), icon = QStringLiteral("vcs-update-required");
        } else if (mark == QLatin1String("paused")) {
            state = tr_("Waiting: the sync is paused"), icon = QStringLiteral("emblem-pause");
        } else if (mark == QLatin1String("conflict")) {
            state = tr_("A conflict copy: both versions kept"), icon = QStringLiteral("emblem-warning");
        } else {
            state = tr_("Cannot be kept: a link, or a name the server refuses"), icon = QStringLiteral("emblem-error");
        }
        QAction *said = menu->addAction(QIcon::fromTheme(icon), state);
        said->setEnabled(false);
        menu->addSeparator();
        const bool there = top || mark == QLatin1String("online") || mark == QLatin1String("kept") || mark == QLatin1String("conflict");
        auto add = [&](const QString &text, const QString &iconName, const QString &op, const QString &see) {
            QAction *a = menu->addAction(QIcon::fromTheme(iconName), text);
            QObject::connect(a, &QAction::triggered, a, [op, path, see] { tell(op, path, see); });
            return a;
        };
        add(tr_("Open on the web"), QStringLiteral("internet-web-browser"), QStringLiteral("open"), QStringLiteral("web"))->setEnabled(there);
        if (!top) {
            add(tr_("Share…"), QStringLiteral("emblem-shared"), QStringLiteral("open"), QStringLiteral("share"))->setEnabled(there);
        }
        if (!dir) {
            add(tr_("Version history…"), QStringLiteral("view-history"), QStringLiteral("open"), QStringLiteral("versions"))->setEnabled(there);
        }
        if (m.value(QStringLiteral("on_demand")).toBool() && mark != QLatin1String("problem")) {
            menu->addSeparator();
            add(tr_("Keep on this device"), QStringLiteral("download"), QStringLiteral("keep"), QString());
            add(tr_("Free up space"), QStringLiteral("folder-cloud"), QStringLiteral("free"), QString());
        }
        add(tr_("Sync now"), QStringLiteral("view-refresh"), QStringLiteral("sync"), QString());
        return {sub};
    }
};

K_PLUGIN_CLASS_WITH_JSON(KeptBoxActions, "keptboxactions.json")

#include "keptboxactions.moc"
