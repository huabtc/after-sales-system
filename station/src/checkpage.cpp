#include "checkpage.h"

#include "config.h"

#include <QCheckBox>
#include <QFrame>
#include <QHBoxLayout>
#include <QLabel>
#include <QLineEdit>
#include <QPushButton>
#include <QScrollArea>
#include <QStyle>
#include <QVBoxLayout>

static QLabel *text(const QString &s, const char *name = nullptr)
{
    auto *l = new QLabel(s);
    l->setTextFormat(Qt::PlainText); // names and descriptions come from other people
    l->setWordWrap(true);
    if (name)
        l->setObjectName(name);
    return l;
}

CheckPage::CheckPage(QWidget *parent) : QWidget(parent)
{
    auto *all = new QVBoxLayout(this);
    all->setContentsMargins(0, 0, 0, 0);
    all->setSpacing(12);
    title = text({}, "headline");
    all->addWidget(title);
    all->addWidget(text(say("请开箱，核对产品和序列号。把序列号条码对准摄像头，会自动核对。",
        "Open the box and compare the product and serial number. Hold the serial barcode to the camera to check it.")));

    auto *scroll = new QScrollArea;
    scroll->setWidgetResizable(true);
    scroll->setFrameShape(QFrame::NoFrame);
    auto *inside = new QWidget;
    list = new QVBoxLayout(inside);
    list->setContentsMargins(0, 0, 8, 0);
    list->addStretch();
    scroll->setWidget(inside);
    all->addWidget(scroll, 1);

    extra = new QLineEdit;
    extra->setObjectName("extra");
    extra->setPlaceholderText(say("箱子里有预报以外的东西时，写在这里", "Anything in the box that was not forecast"));
    connect(extra, &QLineEdit::textChanged, this, &CheckPage::refresh);
    all->addWidget(extra);
    hint = text({}, "hint");
    all->addWidget(hint);

    auto *buttons = new QHBoxLayout;
    main = new QPushButton;
    main->setObjectName("main");
    camera = new QPushButton(say("拍照", "Take photo"));
    skip = new QPushButton(say("先放一边，扫下一个", "Later, scan the next one"));
    buttons->addWidget(main, 2);
    buttons->addWidget(camera);
    buttons->addWidget(skip);
    all->addLayout(buttons);
    connect(main, &QPushButton::clicked, this, &CheckPage::confirmed);
    connect(camera, &QPushButton::clicked, this, &CheckPage::photo);
    connect(skip, &QPushButton::clicked, this, &CheckPage::later);
}

void CheckPage::open(const QJsonObject &parcel, const QStringList &seen)
{
    rows.clear();
    outside = seen;
    version = parcel["version"].toInt();
    title->setText(say("有退货预报", "Forecast found") + "  " + parcel["tracking"].toString());
    extra->clear();
    delete holder;
    holder = new QWidget;
    auto *column = new QVBoxLayout(holder);
    column->setContentsMargins(0, 0, 0, 0);
    column->setSpacing(12);

    struct Kind { const char *code; QString label; };
    const Kind kinds[] = {
        {"missing", say("箱子里没有", "Not in the box")},
        {"wrong_product", say("产品不对", "Wrong product")},
        {"damaged", say("有损坏", "Damaged")},
        {"incomplete", say("配件不全", "Accessories missing")},
        {"other", say("其他", "Other")},
    };
    const QJsonArray items = parcel["items"].toArray();
    for (const auto &v : items) {
        const QJsonObject o = v.toObject();
        Row r;
        r.id = o["id"].toInteger();
        r.expected = o["serial"].toString();
        auto *card = new QFrame;
        card->setObjectName("card");
        auto *box = new QVBoxLayout(card);
        const QString en = o["product_en"].toString();
        box->addWidget(text(english() && !en.isEmpty() ? en : o["product"].toString(), "product"));
        QStringList about{o["maker"].toString()};
        for (const char *k : {"return_number", "order_number"})
            if (o[k].isString())
                about << o[k].toString();
        box->addWidget(text(about.join("  ·  ")));
        if (const QString d = o["description"].toString(); !d.isEmpty())
            box->addWidget(text(d));

        auto *line = new QHBoxLayout;
        r.serial = new QLineEdit;
        r.serial->setObjectName("serial");
        r.serial->setPlaceholderText(r.expected.isEmpty() ? say("机器上的序列号，没有可不填", "Serial number on the product, if it has one") : say("机器上的序列号", "Serial number on the product"));
        r.use = new QPushButton;
        r.use->hide();
        r.match = text({}, "match");
        if (!r.expected.isEmpty())
            box->addWidget(text(say("预报的序列号：", "Forecast serial number: ") + r.expected, "expected"));
        line->addWidget(r.serial, 2);
        line->addWidget(r.use);
        box->addLayout(line);
        box->addWidget(r.match);
        auto *checks = new QHBoxLayout;
        for (const Kind &k : kinds) {
            auto *c = new QCheckBox(k.label);
            c->setProperty("code", k.code);
            connect(c, &QCheckBox::toggled, this, &CheckPage::refresh);
            checks->addWidget(c);
            r.problems << c;
        }
        checks->addStretch();
        box->addLayout(checks);
        r.note = new QLineEdit;
        r.note->setObjectName("note");
        r.note->setPlaceholderText(say("说明", "Note"));
        box->addWidget(r.note);
        connect(r.serial, &QLineEdit::textChanged, this, &CheckPage::refresh);
        connect(r.note, &QLineEdit::textChanged, this, &CheckPage::refresh);
        connect(r.use, &QPushButton::clicked, r.serial, [use = r.use, serial = r.serial] { serial->setText(use->property("code").toString()); });
        column->addWidget(card);
        rows << r;
    }
    list->insertWidget(0, holder);
    setBusy(false);
    refresh();
}

static QString bare(const QString &s) { return s.trimmed().toUpper(); }

bool CheckPage::absent(const Row &r) const { return r.problems[0]->isChecked() || r.problems[1]->isChecked(); }

bool CheckPage::wrongSerial(const Row &r) const
{
    return !r.expected.isEmpty() && !absent(r) && !bare(r.serial->text()).isEmpty() && bare(r.serial->text()) != bare(r.expected);
}

bool CheckPage::offer(const QString &code)
{
    for (Row &r : rows)
        if (!r.expected.isEmpty() && bare(code) == bare(r.expected)) {
            const bool fresh = bare(r.serial->text()) != bare(code);
            r.serial->setText(code);
            return fresh;
        }
    if (outside.contains(code) || code.size() > 60)
        return false;
    // Not what was expected. It may be any barcode in the box, so a person decides.
    for (Row &r : rows) {
        r.use->setText(say("填入 ", "Use ") + code);
        r.use->setProperty("code", code);
        r.use->setVisible(bare(r.serial->text()) != bare(r.expected) || r.expected.isEmpty());
    }
    return false;
}

bool CheckPage::differs() const
{
    for (const Row &r : rows) {
        if (wrongSerial(r))
            return true;
        for (const QCheckBox *c : r.problems)
            if (c->isChecked())
                return true;
    }
    return !extra->text().trimmed().isEmpty();
}

QString CheckPage::missing() const
{
    for (const Row &r : rows) {
        bool problem = false;
        for (const QCheckBox *c : r.problems)
            problem |= c->isChecked();
        if (!r.expected.isEmpty() && !problem && bare(r.serial->text()).isEmpty())
            return say("还要扫描或输入序列号", "Scan or type the serial number");
        if (r.problems.last()->isChecked() && r.note->text().trimmed().isEmpty())
            return say("选了“其他”，请写说明", "Write a note for “Other”");
    }
    return {};
}

void CheckPage::refresh()
{
    for (Row &r : rows) {
        const QString got = bare(r.serial->text());
        const bool wrong = wrongSerial(r), right = !r.expected.isEmpty() && got == bare(r.expected);
        r.match->setVisible(wrong || right);
        r.match->setText(wrong ? say("和预报的序列号不一致", "Differs from the forecast") : say("序列号一致", "Serial number matches"));
        r.match->setProperty("wrong", wrong);
        r.match->style()->unpolish(r.match);
        r.match->style()->polish(r.match);
        if (right)
            r.use->hide();
    }
    hint->setText(missing());
    hint->setVisible(!hint->text().isEmpty());
    main->setEnabled(hint->text().isEmpty());
    main->setText(differs() ? say("不一致，登记收货异常", "Differs: register the problem") : say("一致，确认收货", "As forecast: receive"));
    main->setProperty("wrong", differs());
    main->style()->unpolish(main);
    main->style()->polish(main);
}

QJsonObject CheckPage::result() const
{
    QJsonArray items;
    for (const Row &r : rows) {
        QJsonArray problems;
        for (const QCheckBox *c : r.problems)
            if (c->isChecked())
                problems << c->property("code").toString();
        items << QJsonObject{{"id", r.id}, {"serial", r.serial->text().trimmed()}, {"problems", problems}, {"note", r.note->text().trimmed()}};
    }
    return {{"version", version}, {"items", items}, {"extra", extra->text().trimmed()}};
}

void CheckPage::setBusy(bool busy)
{
    main->setEnabled(!busy && missing().isEmpty());
    skip->setEnabled(!busy);
    camera->setEnabled(!busy);
}
