#include "config.h"
#include "window.h"

#include <QApplication>
#include <QCommandLineParser>
#include <QMessageBox>
#include <cstdio>

int main(int argc, char **argv)
{
    QApplication app(argc, argv);
    app.setApplicationName("aftersales-station");
    QCommandLineParser args;
    args.addHelpOption();
    args.addOption({"config", "Settings file.", "file", "station.json"});
    args.addOption({"window", "Open in a window instead of full screen."});
    args.addOption({"label", "Draw a sample label into this picture file and quit.", "file"});
    args.process(app);

    Config config;
    if (const QString bad = Config::load(args.value("config"), config); !bad.isEmpty()) {
        std::fprintf(stderr, "%s\n", qPrintable(bad));
        QMessageBox::critical(nullptr, app.applicationName(), bad);
        return 1;
    }
    if (args.isSet("label"))
        return drawLabel({"EX-000000", "1Z999AA10123456784", say("测试", "Sample"), QDateTime::currentDateTime()}, config.printer).save(args.value("label")) ? 0 : 1;

    Window w(config);
    w.resize(1280, 800);
    args.isSet("window") ? w.show() : w.showFullScreen();
    w.start();
    return app.exec();
}
