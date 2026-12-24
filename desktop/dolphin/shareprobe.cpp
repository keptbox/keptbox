// The share probe does what KDE's Share menu does: finds the plugins for the files named, prints what each is called there, and runs
// KeptBox's with them. Driven by tools/dolphin.sh, with the plugin and a menu entry in folders of their own.

#include <QApplication>
#include <QJsonArray>
#include <QJsonObject>
#include <QTimer>
#include <QUrl>
#include <cstdio>
#include <purpose/alternativesmodel.h>
#include <purpose/configuration.h>
#include <purpose/job.h>

int main(int argc, char **argv)
{
    QApplication app(argc, argv);
    QJsonArray urls;
    for (int i = 1; i < argc; ++i) {
        urls.append(QUrl::fromLocalFile(QString::fromLocal8Bit(argv[i])).toString());
    }
    Purpose::AlternativesModel model;
    model.setPluginType(QStringLiteral("Export"));
    model.setInputData({{QStringLiteral("mimeType"), QStringLiteral("text/plain")}, {QStringLiteral("urls"), urls}});
    int ours = -1;
    for (int i = 0; i < model.rowCount(); ++i) {
        const QModelIndex at = model.index(i);
        printf("%s\t%s\n", qPrintable(at.data(Purpose::AlternativesModel::PluginIdRole).toString()),
               qPrintable(at.data(Purpose::AlternativesModel::ActionDisplayRole).toString()));
        if (at.data(Purpose::AlternativesModel::PluginIdRole).toString() == QLatin1String("keptboxshare")) {
            ours = i;
        }
    }
    fflush(stdout);
    if (ours < 0) {
        return 1;
    }
    Purpose::Configuration *c = model.configureJob(ours);
    c->setUseSeparateProcess(false);
    if (!c->isReady()) {
        fprintf(stderr, "it asks something first\n");
        return 1;
    }
    Purpose::Job *job = c->createJob();
    QObject::connect(job, &KJob::result, &app, [](KJob *j) {
        if (j->error()) {
            fprintf(stderr, "%s\n", qPrintable(j->errorString()));
        }
        QTimer::singleShot(1500, qApp, [j, e = j->error()] { qApp->exit(e ? 1 : 0); });
    });
    job->start();
    return app.exec();
}
