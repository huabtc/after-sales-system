#pragma once

#include "config.h"

#include <QDateTime>
#include <QImage>

struct Label {
    QString number;   // EX-000123
    QString tracking;
    QString center;
    QDateTime arrived;
};

// The label is drawn as a picture, so Chinese prints on any printer.
QImage drawLabel(const Label &label, const PrinterConfig &printer);
QByteArray toZpl(const QImage &image);
QByteArray toTspl(const QImage &image, const PrinterConfig &printer);
