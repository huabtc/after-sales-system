#pragma once

#include <QString>
#include <QUrl>

struct PrinterConfig {
    QString language = "zpl"; // zpl or tspl
    QString device;           // such as /dev/usb/lp0
    QString address;          // host or host:port of a network printer
    QString queue;            // a CUPS queue; the label is sent as it is
    int widthMm = 100, heightMm = 60, dpi = 203;
};

struct Config {
    QUrl server;
    QString token;
    QString camera; // part of a camera's name; empty for the first one; images:DIR to try without a camera
    PrinterConfig printer;

    // Returns an empty string, or what is wrong with the file.
    static QString load(const QString &path, Config &out);
};

// Both languages stand side by side, so a text cannot exist in only one of them.
void useEnglish(bool on);
bool english();
QString say(const char *zh, const char *en);
