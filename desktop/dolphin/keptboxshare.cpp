// KeptBox in KDE's Share menu (ADR 0098): the files chosen, in Dolphin or in any KDE program, are handed to the KeptBox program, which asks
// where on the server they go and sends them. This only starts it, by its menu entry (Exec=… send %F).

#include <KIO/ApplicationLauncherJob>
#include <KPluginFactory>
#include <KService>

#include <QJsonArray>
#include <QJsonObject>
#include <QTimer>
#include <QUrl>
#include <purpose/pluginbase.h>

class KeptBoxShareJob : public Purpose::Job
{
    Q_OBJECT

public:
    using Purpose::Job::Job;

    void start() override
    {
        const KService::Ptr program = KService::serviceByDesktopName(QStringLiteral("app.keptbox.desktop"));
        if (!program) {
            QTimer::singleShot(0, this, [this] {
                setError(KJob::UserDefinedError);
                setErrorText(QStringLiteral("KeptBox is not installed"));
                emitResult();
            });
            return;
        }
        QList<QUrl> urls;
        const QJsonArray chosen = data().value(QLatin1String("urls")).toArray();
        for (const QJsonValue &u : chosen) {
            urls.append(QUrl(u.toString()));
        }
        auto *job = new KIO::ApplicationLauncherJob(program);
        job->setUrls(urls);
        connect(job, &KJob::result, this, [this](KJob *done) {
            if (done->error()) {
                setError(done->error());
                setErrorText(done->errorString());
            } else {
                setOutput({{QStringLiteral("url"), QString()}});
            }
            emitResult();
        });
        job->start();
    }
};

class KeptBoxShare : public Purpose::PluginBase
{
    Q_OBJECT

public:
    using PluginBase::PluginBase;
    Purpose::Job *createJob() const override
    {
        return new KeptBoxShareJob(nullptr);
    }
};

K_PLUGIN_CLASS_WITH_JSON(KeptBoxShare, "keptboxshare.json")

#include "keptboxshare.moc"
