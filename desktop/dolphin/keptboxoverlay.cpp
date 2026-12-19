// KeptBox's marks in Dolphin (K1816, ADR 0046): each file and folder in a kept folder shows whether it is
// kept, going, a conflict copy, or cannot be kept. Dolphin asks this plugin for each item it shows; the
// plugin answers from what it was told and asks the KeptBox program, on its socket, for the rest. When the
// answer comes, or the program says something changed, Dolphin is told which items to draw again.
//
// The socket ($XDG_RUNTIME_DIR/keptbox/desktop.sock) speaks one JSON object a line; see
// server/internal/desktop/socket_linux.go. With no program running, nothing is marked.

#include <KOverlayIconPlugin>

#include <QHash>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLocalSocket>
#include <QStandardPaths>
#include <QTimer>
#include <QUrl>

class KeptBoxOverlay : public KOverlayIconPlugin
{
    Q_PLUGIN_METADATA(IID "org.keptbox.overlayiconplugin" FILE "keptboxoverlay.json")
    Q_OBJECT

public:
    KeptBoxOverlay()
    {
        connect(&m_socket, &QLocalSocket::connected, this, [this] { m_backoff = 1000; });
        connect(&m_socket, &QLocalSocket::readyRead, this, &KeptBoxOverlay::read);
        connect(&m_socket, &QLocalSocket::disconnected, this, &KeptBoxOverlay::lost);
        connect(&m_socket, &QLocalSocket::errorOccurred, this, [this](QLocalSocket::LocalSocketError) {
            if (m_socket.state() == QLocalSocket::UnconnectedState) {
                lost();
            }
        });
        m_retry.setSingleShot(true);
        connect(&m_retry, &QTimer::timeout, this, &KeptBoxOverlay::connectToProgram);
        connectToProgram();
    }

    QStringList getOverlays(const QUrl &url) override
    {
        if (!url.isLocalFile() || m_folders.isEmpty()) {
            return {};
        }
        const QString path = url.toLocalFile();
        if (!inKept(path)) {
            return {};
        }
        auto known = m_marks.constFind(path);
        if (known != m_marks.constEnd()) {
            return overlays(*known);
        }
        ask(path);
        return {};
    }

private:
    static QStringList overlays(const QString &mark)
    {
        if (mark == QLatin1String("online")) {
            return {QStringLiteral("folder-cloud")};
        }
        if (mark == QLatin1String("kept")) {
            return {QStringLiteral("emblem-success")};
        }
        if (mark == QLatin1String("going")) {
            return {QStringLiteral("vcs-update-required")};
        }
        if (mark == QLatin1String("paused")) {
            return {QStringLiteral("emblem-pause")};
        }
        if (mark == QLatin1String("conflict")) {
            return {QStringLiteral("emblem-warning")};
        }
        if (mark == QLatin1String("problem")) {
            return {QStringLiteral("emblem-error")};
        }
        return {};
    }

    bool inKept(const QString &path) const
    {
        for (const QString &f : m_folders) {
            if (path == f || path.startsWith(f + QLatin1Char('/'))) {
                return true;
            }
        }
        return false;
    }

    void connectToProgram()
    {
        const QString run = QStandardPaths::writableLocation(QStandardPaths::RuntimeLocation);
        if (run.isEmpty() || m_socket.state() != QLocalSocket::UnconnectedState) {
            return;
        }
        m_socket.connectToServer(run + QStringLiteral("/keptbox/desktop.sock"));
    }

    void ask(const QString &path)
    {
        if (m_socket.state() != QLocalSocket::ConnectedState || m_asked.contains(path)) {
            return;
        }
        m_asked.insert(path);
        const QJsonObject q{{QStringLiteral("op"), QStringLiteral("mark")}, {QStringLiteral("path"), path}};
        m_socket.write(QJsonDocument(q).toJson(QJsonDocument::Compact) + '\n');
    }

    void read()
    {
        while (m_socket.canReadLine()) {
            const QJsonObject m = QJsonDocument::fromJson(m_socket.readLine()).object();
            const QString op = m.value(QStringLiteral("op")).toString();
            const QString path = m.value(QStringLiteral("path")).toString();
            if (op == QLatin1String("folders")) {
                m_folders.clear();
                const QJsonArray fs = m.value(QStringLiteral("folders")).toArray();
                for (const auto &f : fs) {
                    m_folders.append(f.toString());
                }
                forgetOutside();
            } else if (op == QLatin1String("mark")) {
                m_asked.remove(path);
                const QString mark = m.value(QStringLiteral("mark")).toString();
                auto was = m_marks.find(path);
                if (was != m_marks.end() && *was == mark) {
                    continue;
                }
                if (m_marks.size() > 100000) {
                    m_marks.clear(); // asked again as they are shown
                }
                m_marks.insert(path, mark);
                Q_EMIT overlaysChanged(QUrl::fromLocalFile(path), overlays(mark));
            } else if (op == QLatin1String("changed")) {
                const QStringList shown = m_marks.keys();
                for (const QString &p : shown) {
                    if (p == path || p.startsWith(path + QLatin1Char('/'))) {
                        ask(p);
                    }
                }
            }
        }
    }

    // forgetOutside takes the marks off what is no longer in a kept folder.
    void forgetOutside()
    {
        for (auto it = m_marks.begin(); it != m_marks.end();) {
            if (inKept(it.key())) {
                ++it;
                continue;
            }
            Q_EMIT overlaysChanged(QUrl::fromLocalFile(it.key()), {});
            it = m_marks.erase(it);
        }
    }

    // lost is the program gone: nothing is marked, and it is looked for again, less often each time.
    void lost()
    {
        m_folders.clear();
        m_asked.clear();
        forgetOutside();
        m_retry.start(m_backoff);
        m_backoff = qMin(m_backoff * 2, 30000);
    }

    QLocalSocket m_socket;
    QTimer m_retry;
    int m_backoff = 1000;
    QStringList m_folders;
    QHash<QString, QString> m_marks;
    QSet<QString> m_asked;
};

#include "keptboxoverlay.moc"
