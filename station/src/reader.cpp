#include "reader.h"

#include <ZXing/ReadBarcode.h>

QStringList readBarcodes(const QImage &image)
{
    using namespace ZXing;
    const QImage g = image.convertToFormat(QImage::Format_Grayscale8);
    if (g.isNull())
        return {};
    ReaderOptions o;
    o.setFormats(BarcodeFormat::Code128 | BarcodeFormat::Code39 | BarcodeFormat::ITF | BarcodeFormat::DataMatrix | BarcodeFormat::QRCode);
    o.setTextMode(TextMode::Plain);
    QStringList out;
    for (const auto &r : ReadBarcodes(ImageView(g.constBits(), g.width(), g.height(), ImageFormat::Lum, int(g.bytesPerLine())), o)) {
        const QString s = QString::fromStdString(r.text());
        if (r.isValid() && !s.isEmpty() && s.size() <= 200 && !out.contains(s))
            out << s;
    }
    return out;
}

QStringList Gate::see(const QStringList &codes, qint64 now)
{
    for (const QString &c : codes) {
        const auto it = last.constFind(c);
        if (it == last.constEnd() || now - *it > away) {
            if (waiting.isEmpty())
                since = now;
            if (!waiting.contains(c))
                waiting << c;
        }
        last[c] = now;
    }
    if (waiting.isEmpty() || now - since < together)
        return {};
    // Include what was already in view: the tracking number may be among it.
    for (auto it = last.constBegin(); it != last.constEnd(); ++it)
        if (now - it.value() <= together && !waiting.contains(it.key()))
            waiting << it.key();
    last.removeIf([now](const auto &e) { return now - e.value() > away; });
    return std::exchange(waiting, {});
}

void Gate::touch(const QStringList &codes, qint64 now)
{
    for (const QString &c : codes)
        if (const auto it = last.find(c); it != last.end())
            *it = now;
}
