#pragma once

#include <QElapsedTimer>
#include <QHash>
#include <QImage>
#include <QObject>
#include <QStringList>

// Every barcode in a picture, of the kinds used on parcels and products.
QStringList readBarcodes(const QImage &image);

// Reads frames on its own thread.
class Reader : public QObject {
    Q_OBJECT
public slots:
    void read(const QImage &image) { emit done(readBarcodes(image)); }
signals:
    void done(const QStringList &codes);
};

// A barcode stays in view for many frames but counts once, until it has been
// away for a while. Barcodes that appear together are handed on together, because
// a shipping label has several and only one is the tracking number.
class Gate {
public:
    static constexpr qint64 away = 3000, together = 400;
    // Returns what to act on now, usually nothing.
    QStringList see(const QStringList &codes, qint64 now);
    // Barcodes seen while nothing can be done with them: those known stay known.
    void touch(const QStringList &codes, qint64 now);
    void forget() { last.clear(); waiting.clear(); }

private:
    QHash<QString, qint64> last;
    QStringList waiting;
    qint64 since = 0;
};
