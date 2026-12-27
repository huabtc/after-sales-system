#include "checkpage.h"
#include "config.h"
#include "label.h"
#include "printer.h"
#include "reader.h"

#include <QCheckBox>
#include <QLineEdit>
#include <QPainter>
#include <QPushButton>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTemporaryDir>
#include <QTest>
#include <QThread>
#include <ZXing/BitMatrix.h>
#include <ZXing/MultiFormatWriter.h>

static const Label sample{"EX-000123", "1Z999AA10123456784", "加州维修中心", QDateTime(QDate(2026, 12, 27), QTime(9, 30))};

static void bars(QPainter &p, int x, int y, const std::string &code, int module = 3)
{
    const auto m = ZXing::MultiFormatWriter(ZXing::BarcodeFormat::Code128).setMargin(0).encode(code, 0, 1);
    for (int i = 0; i < m.width(); ++i)
        if (m.get(i, 0))
            p.fillRect(x + i * module, y, module, 110, Qt::black);
}

// Turns printer data back into the picture a printer would make.
static QImage picture(const QByteArray &data, int stride, int height, bool blackIsOne)
{
    QImage img(stride * 8, height, QImage::Format_Grayscale8);
    for (int y = 0; y < height; ++y)
        for (int x = 0; x < stride * 8; ++x) {
            const bool one = data[y * stride + x / 8] & (0x80 >> (x % 8));
            img.scanLine(y)[x] = one == blackIsOne ? 0 : 255;
        }
    return img;
}

static bool samePicture(const QImage &a, const QImage &printed)
{
    for (int y = 0; y < a.height(); ++y)
        for (int x = 0; x < a.width(); ++x)
            if ((a.constScanLine(y)[x] < 128) != (printed.constScanLine(y)[x] < 128))
                return false;
    return true;
}

class StationTest : public QObject {
    Q_OBJECT
private slots:
    void readsEveryBarcodeOnALabel()
    {
        QImage img(1400, 900, QImage::Format_RGB32);
        img.fill(QColor(230, 225, 215));
        QPainter p(&img);
        p.translate(120, 120);
        p.rotate(4); // boxes are never straight
        bars(p, 0, 0, "42094107");
        bars(p, 0, 250, "1Z999AA10123456784");
        p.end();
        const QStringList got = readBarcodes(img);
        QVERIFY(got.contains("1Z999AA10123456784"));
        QVERIFY(got.contains("42094107"));
        QVERIFY(readBarcodes(QImage()).isEmpty());
    }

    void readsUspsWithSeparators()
    {
        QImage img(1500, 300, QImage::Format_RGB32);
        img.fill(Qt::white);
        QPainter p(&img);
        // U+00F1 stands for FNC1, which starts the barcode and ends the ZIP code.
        bars(p, 60, 60, "\u00f142094107\u00f19400111899223857982012");
        p.end();
        const QStringList got = readBarcodes(img);
        QCOMPARE(got.size(), 1);
        QString digits = got[0];
        QCOMPARE(digits.remove(QRegularExpression("\\D")), "420941079400111899223857982012");
    }

    void countsABarcodeOnce()
    {
        Gate g;
        QVERIFY(g.see({"A"}, 0).isEmpty()); // waits for its neighbours
        QVERIFY(g.see({"B"}, 200).isEmpty());
        QCOMPARE(g.see({"A"}, 500), QStringList({"A", "B"}));
        for (int t = 600; t < 9000; t += 100)
            QVERIFY(g.see({"A"}, t).isEmpty()); // still lying there
        QVERIFY(g.see({}, 13000).isEmpty());
        QVERIFY(g.see({"A"}, 13100).isEmpty());
        QCOMPARE(g.see({}, 13600), QStringList("A")); // came back
        g.touch({"A", "D"}, 16000); // seen while the server was slow
        QVERIFY(g.see({"A"}, 18900).isEmpty());
        QVERIFY(g.see({}, 19400).isEmpty());
        // A number that appears beside one already seen brings it along.
        g.forget();
        g.see({"A"}, 20000);
        g.see({"A"}, 20500);
        g.see({"A", "C"}, 21000);
        QStringList both = g.see({"A", "C"}, 21500);
        both.sort();
        QCOMPARE(both, QStringList({"A", "C"}));
    }

    void labelPrintsAsDrawn_data()
    {
        QTest::addColumn<int>("w");
        QTest::addColumn<int>("h");
        QTest::addColumn<int>("dpi");
        QTest::newRow("100x60") << 100 << 60 << 203;
        QTest::newRow("60x40") << 60 << 40 << 203;
        QTest::newRow("4x6 inch, 300 dpi") << 102 << 152 << 300;
    }
    void labelPrintsAsDrawn()
    {
        QFETCH(int, w);
        QFETCH(int, h);
        QFETCH(int, dpi);
        PrinterConfig pr;
        pr.widthMm = w, pr.heightMm = h, pr.dpi = dpi;
        const QImage img = drawLabel(sample, pr);
        QCOMPARE(readBarcodes(img), QStringList("EX-000123"));
        const int stride = (img.width() + 7) / 8;

        const QByteArray zpl = toZpl(img);
        QVERIFY(zpl.startsWith("^XA^PW" + QByteArray::number(img.width())));
        const QList<QByteArray> parts = zpl.mid(zpl.indexOf("^GFA,")).split(',');
        QCOMPARE(parts[1].toInt(), stride * img.height());
        QCOMPARE(parts[3].toInt(), stride);
        const QByteArray hex = parts[4].left(parts[4].indexOf('^'));
        QCOMPARE(hex.size(), stride * img.height() * 2);
        QVERIFY(samePicture(img, picture(QByteArray::fromHex(hex), stride, img.height(), true)));

        const QByteArray tspl = toTspl(img, pr), head = "BITMAP 0,0," + QByteArray::number(stride) + ',' + QByteArray::number(img.height()) + ",0,";
        const qsizetype at = tspl.indexOf(head);
        QVERIFY(at > 0);
        const QByteArray body = tspl.mid(at + head.size(), stride * img.height());
        QVERIFY(samePicture(img, picture(body, stride, img.height(), false)));
        QCOMPARE(tspl.mid(at + head.size() + body.size()), QByteArray("\r\nPRINT 1,1\r\n"));
    }

    void sendsToDeviceAndNetwork()
    {
        QTemporaryDir dir;
        PrinterConfig pr;
        QVERIFY(!printLabel(sample, pr).isEmpty()); // nothing set up
        pr.device = dir.filePath("none/lp0");
        QVERIFY(!printLabel(sample, pr).isEmpty());
        pr.device = dir.filePath("lp0");
        QFile f(pr.device);
        QVERIFY(f.open(QIODevice::WriteOnly));
        f.close();
        QCOMPARE(printLabel(sample, pr), QString());
        QVERIFY(f.open(QIODevice::ReadOnly));
        const QByteArray want = f.readAll();
        QCOMPARE(want, toZpl(drawLabel(sample, pr)));

        QTcpServer printer;
        QVERIFY(printer.listen(QHostAddress::LocalHost));
        pr.address = "127.0.0.1:" + QString::number(printer.serverPort());
        QString error = "not run";
        std::unique_ptr<QThread> t(QThread::create([&] { error = printLabel(sample, pr); }));
        t->start();
        QVERIFY(printer.waitForNewConnection(5000));
        QTcpSocket *s = printer.nextPendingConnection();
        QByteArray got;
        while (got.size() < want.size() && s->waitForReadyRead(5000))
            got += s->readAll();
        s->disconnectFromHost();
        QVERIFY(t->wait(8000));
        QCOMPARE(error, QString());
        QCOMPARE(got, want);
    }

    void checkPageDecides()
    {
        CheckPage page;
        const QJsonArray items{QJsonObject{{"id", 7}, {"product", "F2"}, {"serial", "SN-1"}, {"return_number", "RMA-000001"}},
            QJsonObject{{"id", 8}, {"product", "Fan"}, {"serial", ""}}};
        page.open({{"version", 3}, {"tracking", "1Z"}, {"items", items}}, {"1Z", "42094107"});
        auto *main = page.findChild<QPushButton *>("main");
        QVERIFY(!main->isEnabled()); // the serial number is still to be read
        QVERIFY(!page.offer("42094107"));
        QVERIFY(page.offer("sn-1"));
        QVERIFY(!page.offer("sn-1")); // already matched
        QVERIFY(main->isEnabled());
        QVERIFY(!page.differs());

        auto *serial = page.findChildren<QLineEdit *>("serial")[0];
        serial->setText("SN-2");
        QVERIFY(page.differs());
        QVERIFY(main->isEnabled());
        serial->setText("SN-1");
        auto *other = page.findChildren<QCheckBox *>().last();
        QCOMPARE(other->property("code").toString(), "other");
        other->setChecked(true);
        QVERIFY(!main->isEnabled()); // needs a note
        page.findChildren<QLineEdit *>("note").last()->setText("wet");
        QVERIFY(main->isEnabled() && page.differs());
        const QJsonObject r = page.result();
        QCOMPARE(r["version"].toInt(), 3);
        const QJsonObject second = r["items"].toArray()[1].toObject();
        QCOMPARE(second["id"].toInt(), 8);
        QCOMPARE(second["problems"].toArray(), QJsonArray{"other"});
        other->setChecked(false);
        page.findChild<QLineEdit *>("extra")->setText("a cable");
        QVERIFY(page.differs());
    }

    void configIsChecked()
    {
        QTemporaryDir dir;
        const auto load = [&](const QByteArray &text) {
            QFile f(dir.filePath("c.json"));
            if (!f.open(QIODevice::WriteOnly))
                return QString("cannot write");
            f.write(text);
            f.close();
            Config c;
            return Config::load(f.fileName(), c);
        };
        const QByteArray base = "{'server':'https://x.example','token':'t'}";
        const auto with = [&](const char *from, const char *to) { return load(QByteArray(base).replace(from, to).replace('\'', '"')); };
        QCOMPARE(with("", ""), QString());
        QCOMPARE(with("https://x.example", "http://localhost:8080"), QString());
        QVERIFY(!with("https", "http").isEmpty()); // the token would travel in the open
        QVERIFY(!with("'t'", "''").isEmpty());
        QVERIFY(!with("'t'", "'t','printer':{'language':'epl'}").isEmpty());
        QVERIFY(!load("{").isEmpty());
    }
};

QTEST_MAIN(StationTest)
#include "station_test.moc"
