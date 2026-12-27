#include "window.h"

#include "printer.h"
#include "sound.h"

#include <QFrame>
#include <QFutureWatcher>
#include <QHBoxLayout>
#include <QLabel>
#include <QLineEdit>
#include <QPainter>
#include <QPushButton>
#include <QStackedWidget>
#include <QStyle>
#include <QVBoxLayout>
#include <QtConcurrentRun>

static const char *look = R"(
QWidget { font-size: 19px; color: #1a2422; background: #f0f3f2; }
QLabel { background: transparent; }
#headline { font-size: 34px; font-weight: 700; }
#detail { font-size: 24px; }
#product { font-size: 24px; font-weight: 700; }
#expected { font-weight: 700; }
#card { background: white; border: 1px solid #d5dbd9; border-radius: 8px; }
#card QCheckBox { background: transparent; spacing: 8px; min-height: 44px; padding-right: 10px; }
QCheckBox::indicator { width: 22px; height: 22px; border: 2px solid #5c6865; border-radius: 5px; background: white; }
QCheckBox::indicator:checked { background: #8a1f11; border-color: #8a1f11; }
QCheckBox:checked { color: #8a1f11; font-weight: 700; }
QLineEdit { background: white; border: 1px solid #87918e; border-radius: 6px; padding: 9px 12px; min-height: 28px; }
QPushButton { background: white; border: 1px solid #87918e; border-radius: 6px; padding: 12px 20px; min-height: 32px; font-weight: 600; }
QPushButton:disabled { background: #dfe4e2; color: #5c6865; border-color: #dfe4e2; }
#main { background: #14532f; border-color: #14532f; color: white; font-size: 23px; }
#main[wrong="true"] { background: #8a1f11; border-color: #8a1f11; }
#main:disabled, #main[wrong="true"]:disabled { background: #dfe4e2; color: #5c6865; border-color: #dfe4e2; }
#match { color: #14532f; font-weight: 700; }
#match[wrong="true"] { color: #8a1f11; }
#hint { color: #6b3d00; font-weight: 600; }
#trouble { background: #fbe3df; color: #8a1f11; padding: 10px 14px; border-radius: 6px; }
#notice { background: #dce9f7; color: #12406f; padding: 10px 14px; border-radius: 6px; }
#message { border-radius: 10px; }
#message[tone="0"] { background: #dfe7e5; }
#message[tone="1"] { background: #ddefe6; }
#message[tone="2"] { background: #ffe9c7; }
#message[tone="3"] { background: #fbe3df; }
)";

void Preview::paintEvent(QPaintEvent *)
{
    QPainter p(this);
    p.fillRect(rect(), QColor("#12312f"));
    if (image.isNull())
        return;
    const QSize s = image.size().scaled(size(), Qt::KeepAspectRatio);
    p.setRenderHint(QPainter::SmoothPixmapTransform);
    p.drawImage(QRect(QPoint((width() - s.width()) / 2, (height() - s.height()) / 2), s), image);
}

static QLabel *plain(const char *name)
{
    auto *l = new QLabel;
    l->setObjectName(name);
    l->setTextFormat(Qt::PlainText);
    l->setWordWrap(true);
    return l;
}

Window::Window(const Config &c) : config(c), server(c), camera(c.camera)
{
    setWindowTitle(say("退货包裹扫描台", "Returned parcel station"));
    setStyleSheet(look);
    auto *all = new QHBoxLayout(this);
    all->setContentsMargins(20, 20, 20, 20);
    all->setSpacing(20);

    auto *left = new QVBoxLayout;
    left->setSpacing(12);
    place = plain("place");
    left->addWidget(place);
    preview = new Preview;
    preview->setMinimumSize(420, 260);
    left->addWidget(preview, 1);
    trouble = plain("trouble");
    trouble->hide();
    left->addWidget(trouble);
    auto *how = plain("how");
    how->setText(say("条码扫不出来时，在这里输入，按回车。扫码枪也可以用：", "If a barcode does not read, type it here and press Enter. A handheld scanner works too:"));
    left->addWidget(how);
    manual = new QLineEdit;
    manual->setObjectName("manual");
    left->addWidget(manual);
    all->addLayout(left, 2);

    auto *right = new QVBoxLayout;
    right->setSpacing(12);
    notice = plain("notice");
    notice->hide();
    right->addWidget(notice);
    pages = new QStackedWidget;
    message = new QFrame;
    message->setObjectName("message");
    auto *m = new QVBoxLayout(message);
    m->setContentsMargins(32, 32, 32, 32);
    m->setSpacing(20);
    headline = plain("headline");
    detail = plain("detail");
    m->addStretch();
    m->addWidget(headline);
    m->addWidget(detail);
    auto *buttons = new QHBoxLayout;
    yes = new QPushButton(say("是，这是快递单号", "Yes, that is the tracking number"));
    no = new QPushButton(say("不是", "No"));
    again = new QPushButton(say("再打印一张", "Print again"));
    photo = new QPushButton(say("拍照", "Take photo"));
    for (QPushButton *b : {yes, no, again, photo})
        buttons->addWidget(b);
    buttons->addStretch();
    m->addLayout(buttons);
    m->addStretch();
    check = new CheckPage;
    pages->addWidget(message);
    pages->addWidget(check);
    right->addWidget(pages, 1);
    all->addLayout(right, 3);

    // A handheld barcode scanner types into this field too.
    connect(manual, &QLineEdit::returnPressed, this, [this] {
        const QString code = manual->text().trimmed();
        if (code.isEmpty() || busy)
            return;
        manual->clear();
        if (pages->currentWidget() == check)
            check->offer(code);
        else
            scan({code}, true);
    });
    connect(yes, &QPushButton::clicked, this, [this] { scan({unsure}, true); });
    connect(no, &QPushButton::clicked, this, &Window::ready);
    connect(again, &QPushButton::clicked, this, &Window::print);
    connect(photo, &QPushButton::clicked, this, &Window::takePhoto);
    connect(check, &CheckPage::photo, this, &Window::takePhoto);
    connect(check, &CheckPage::later, this, &Window::ready);
    connect(check, &CheckPage::confirmed, this, &Window::finishCheck);

    reader.moveToThread(&thread);
    connect(this, &Window::toRead, &reader, &Reader::read);
    connect(&reader, &Reader::done, this, [this](const QStringList &codes) {
        reading = false;
        seen(codes);
    });
    connect(&camera, &Camera::frame, this, [this](const QImage &img) {
        preview->set(img);
        if (reading) // skip pictures while one is being read
            return;
        reading = true;
        emit toRead(img);
    });
    connect(&camera, &Camera::problem, this, [this](const QString &text) {
        trouble->setText(text);
        trouble->setVisible(!text.isEmpty());
    });
    clock.start();
    ready();
}

Window::~Window()
{
    thread.quit();
    thread.wait();
}

void Window::start()
{
    thread.start();
    camera.start();
    hello();
}

void Window::hello()
{
    server.station([this](const QString &error, const QJsonObject &o) {
        if (!error.isEmpty()) {
            place->setText(errorText(error));
            QTimer::singleShot(5000, this, &Window::hello);
            return;
        }
        const QString en = o["org_en"].toString();
        label.center = english() && !en.isEmpty() ? en : o["org"].toString();
        place->setText(label.center + "  ·  " + o["name"].toString() + "  ·  " + say("负责人 ", "Answers for it: ") + o["person"].toString());
    });
}

void Window::say_(Tone tone, const QString &head, const QString &more)
{
    pages->setCurrentWidget(message);
    message->setProperty("tone", int(tone));
    message->style()->unpolish(message);
    message->style()->polish(message);
    headline->setText(head);
    detail->setText(more);
    detail->setVisible(!more.isEmpty());
    for (QPushButton *b : {yes, no, again, photo})
        b->hide();
    manual->setFocus();
}

void Window::ready()
{
    parcel = 0;
    say_(Calm, say("请把快递单号对准摄像头", "Hold the shipping label to the camera"));
}

void Window::seen(const QStringList &codes)
{
    if (busy)
        return gate.touch(codes, clock.elapsed());
    const QStringList fresh = gate.see(codes, clock.elapsed());
    if (fresh.isEmpty())
        return;
    // With a box open, barcodes are serial numbers. The next parcel waits until
    // this one is confirmed or put aside, so nothing entered is lost.
    if (pages->currentWidget() == check) {
        for (const QString &c : fresh)
            if (check->offer(c))
                playGood();
        return;
    }
    scan(fresh, false);
}

void Window::scan(const QStringList &codes, bool confirmed)
{
    busy = true;
    notice->hide();
    server.scan(codes, confirmed, [this, codes](const QString &error, const QJsonObject &answer) {
        busy = false;
        if (!error.isEmpty()) {
            gate.forget(); // the label is still there, so it is tried again
            parcel = 0;
            playAttention();
            return say_(Bad, errorText(error));
        }
        scanned(answer, codes);
    });
}

void Window::scanned(const QJsonObject &answer, const QStringList &codes)
{
    const QString state = answer["state"].toString(), code = answer["code"].toString();
    if (state == "ignored")
        return;
    if (state == "unsure") {
        unsure = code;
        parcel = 0;
        playAttention();
        say_(Warn, say("这是快递单号吗？", "Is this the tracking number?"), code);
        yes->show();
        no->show();
        return;
    }
    const QJsonObject p = answer["parcel"].toObject();
    parcel = p["id"].toInteger();
    if (parcel != 0 && parcel == finished && (state == "received" || state == "problem"))
        return; // keep showing how it went
    finished = 0;
    if (state == "waiting") {
        playGood();
        check->open(p, codes);
        pages->setCurrentWidget(check);
        manual->setFocus();
        return;
    }
    if (state == "unclaimed") {
        label.number = p["number"].toString();
        label.tracking = p["tracking"].toString();
        label.arrived = QDateTime::fromString(p["arrived_at"].toString(), Qt::ISODateWithMs).toLocalTime();
        playAttention();
        if (answer["print"].toBool())
            return print();
        say_(Warn, say("异常件 ", "No forecast: ") + label.number, say("已登记，等厂家认领。标签已经打印过。", "Already registered and waiting for a maker to claim it. Its label was printed before."));
        again->show();
        photo->show();
        return;
    }
    if (state == "forward") {
        playAttention();
        return say_(Warn, say("寄错了中心，请转寄", "Wrong center: send it on"), say("预报的收货中心是：", "It was forecast for: ") + p["forward_to"].toString() + "\n" + code);
    }
    playAttention();
    if (state == "problem")
        return say_(Warn, say("已登记收货异常", "A problem is already registered"), code + "\n" + say("等主管在后台处理", "Waiting for a decision on the admin site"));
    const QString number = answer["number"].toString();
    say_(Calm, say("这个包裹已经收过货", "This parcel was received before"), number.isEmpty() ? code : code + "\n" + number);
}

void Window::print()
{
    busy = true;
    const qint64 id = parcel;
    say_(Warn, say("异常件 ", "No forecast: ") + label.number, say("正在打印标签…", "Printing the label…"));
    auto *w = new QFutureWatcher<QString>(this);
    connect(w, &QFutureWatcher<QString>::finished, this, [this, w, id] {
        const QString error = w->result();
        w->deleteLater();
        busy = false;
        if (!error.isEmpty()) {
            playAttention();
            say_(Bad, say("标签没有打印出来", "The label did not print") + "  " + label.number, error);
        } else {
            say_(Warn, say("异常件 ", "No forecast: ") + label.number, say("没有退货预报。请把打印的标签贴到包裹上，放到异常件区。", "No return was forecast. Stick the label on the parcel and put it aside."));
            server.printed(id, [](const QString &, const QJsonObject &) {}); // if this is lost, the next scan prints again
        }
        again->show();
        photo->show();
    });
    w->setFuture(QtConcurrent::run(printLabel, label, config.printer));
}

void Window::finishCheck()
{
    if (busy)
        return;
    busy = true;
    notice->hide();
    check->setBusy(true);
    server.check(parcel, check->result(), [this](const QString &error, const QJsonObject &answer) {
        busy = false;
        check->setBusy(false);
        if (!error.isEmpty()) {
            playAttention();
            notice->setText(errorText(error));
            notice->show();
            return;
        }
        playGood();
        finished = parcel;
        if (answer["status"].toString() == "problem")
            say_(Warn, say("已登记收货异常", "Problem registered"), say("请把包裹放到异常区，等主管处理。可以给产品拍照。", "Put the parcel aside until a manager decides. You can add photos of the product."));
        else
            say_(Good, say("收货成功", "Received"), say("可以扫下一个包裹", "Scan the next parcel"));
        photo->setVisible(answer["status"].toString() == "problem");
    });
}

void Window::takePhoto()
{
    const QImage img = preview->picture();
    if (img.isNull() || parcel == 0)
        return;
    photo->setEnabled(false);
    server.photo(parcel, img, [this](const QString &error, const QJsonObject &) {
        photo->setEnabled(true);
        notice->setText(error.isEmpty() ? say("照片已上传。厂家能看到照片，请不要拍到客户的姓名和地址。", "Photo saved. Makers can see it, so keep customer names and addresses out of the picture.") : errorText(error));
        notice->show();
    });
}
