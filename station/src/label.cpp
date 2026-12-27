#include "label.h"

#include <QFontMetrics>
#include <QPainter>
#include <ZXing/BitMatrix.h>
#include <ZXing/MultiFormatWriter.h>

// The largest size at which the text fits its box.
static void fit(QPainter &p, const QRect &box, const QString &text, int flags, bool bold)
{
    QFont f("Noto Sans CJK SC");
    f.setBold(bold);
    f.setStyleStrategy(QFont::NoAntialias);
    for (int size = box.height(); size > 6; --size) {
        f.setPixelSize(size);
        const QRect r = QFontMetrics(f).boundingRect(text);
        if (r.width() <= box.width() && QFontMetrics(f).height() <= box.height() * 5 / 4)
            break;
    }
    p.setFont(f);
    p.drawText(box, flags | Qt::AlignVCenter | Qt::TextDontClip | Qt::TextSingleLine, text);
}

QImage drawLabel(const Label &label, const PrinterConfig &pr)
{
    const int w = qRound(pr.widthMm / 25.4 * pr.dpi), h = qRound(pr.heightMm / 25.4 * pr.dpi);
    QImage img(w, h, QImage::Format_Grayscale8);
    img.fill(Qt::white);
    QPainter p(&img);
    p.setRenderHint(QPainter::Antialiasing, false);
    p.setPen(Qt::black);

    const int m = w / 25, inner = w - 2 * m;
    int y = m;
    const auto row = [&](int percent) {
        const QRect r(m, y, inner, h * percent / 100);
        y += r.height();
        return r;
    };
    const QRect head = row(19);
    p.fillRect(head, Qt::black);
    p.setPen(Qt::white);
    fit(p, head.adjusted(m / 2, head.height() / 8, -m / 2, -head.height() / 8), "异常件  NO FORECAST", Qt::AlignHCenter, true);
    p.setPen(Qt::black);
    fit(p, row(25), label.number, Qt::AlignHCenter, true);

    // Bars are whole dots wide, or the barcode does not read.
    const QRect bars = row(22);
    const ZXing::BitMatrix code = ZXing::MultiFormatWriter(ZXing::BarcodeFormat::Code128).setMargin(0).encode(label.number.toStdString(), 0, 1);
    const int module = qMax(1, qMin(inner / (code.width() + 20), pr.dpi / 50));
    const int left = (w - code.width() * module) / 2;
    for (int x = 0; x < code.width(); ++x)
        if (code.get(x, 0))
            p.fillRect(left + x * module, bars.y(), module, bars.height(), Qt::black);

    const int rest = (h - m - y) * 100 / h;
    fit(p, row(rest / 2), label.tracking, Qt::AlignHCenter, true);
    fit(p, row(rest / 2).adjusted(0, 2, 0, 0), label.center + "  " + label.arrived.toString("yyyy-MM-dd HH:mm"), Qt::AlignHCenter, false);
    p.end();
    return img;
}

// Rows of bits, padded to whole bytes. Padding stays white.
static QByteArray bits(const QImage &img, bool blackIsOne)
{
    const int stride = (img.width() + 7) / 8;
    QByteArray out(stride * img.height(), blackIsOne ? '\0' : '\xff');
    for (int y = 0; y < img.height(); ++y) {
        const uchar *line = img.constScanLine(y);
        for (int x = 0; x < img.width(); ++x)
            if (line[x] < 128) {
                char &b = out[y * stride + x / 8];
                b = blackIsOne ? b | (0x80 >> (x % 8)) : b & ~(0x80 >> (x % 8));
            }
    }
    return out;
}

QByteArray toZpl(const QImage &img)
{
    const QByteArray size = QByteArray::number((img.width() + 7) / 8 * img.height());
    return "^XA^PW" + QByteArray::number(img.width()) + "^LL" + QByteArray::number(img.height()) + "^LH0,0^FO0,0^GFA," + size + ',' + size + ','
        + QByteArray::number((img.width() + 7) / 8) + ',' + bits(img, true).toHex().toUpper() + "^FS^PQ1^XZ\n";
}

QByteArray toTspl(const QImage &img, const PrinterConfig &pr)
{
    // In a TSPL bitmap a black dot is 0.
    return "SIZE " + QByteArray::number(pr.widthMm) + " mm," + QByteArray::number(pr.heightMm) + " mm\r\nGAP 2 mm,0 mm\r\nDIRECTION 1\r\nCLS\r\nBITMAP 0,0,"
        + QByteArray::number((img.width() + 7) / 8) + ',' + QByteArray::number(img.height()) + ",0," + bits(img, false) + "\r\nPRINT 1,1\r\n";
}
