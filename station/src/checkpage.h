#pragma once

#include <QJsonArray>
#include <QJsonObject>
#include <QWidget>

class QCheckBox;
class QLabel;
class QLineEdit;
class QPushButton;
class QVBoxLayout;

// Compares what is in an opened box with its forecast.
class CheckPage : public QWidget {
    Q_OBJECT
public:
    explicit CheckPage(QWidget *parent = nullptr);
    // seen: barcodes on the outside, which are not serial numbers.
    void open(const QJsonObject &parcel, const QStringList &seen);
    // A barcode seen while the box is open. True when it is an expected serial number.
    bool offer(const QString &code);
    bool differs() const;
    QString missing() const; // what still has to be filled in; empty when ready
    QJsonObject result() const;
    void setBusy(bool busy);
signals:
    void confirmed();
    void later();
    void photo();

private:
    struct Row {
        qint64 id;
        QString expected;
        QLineEdit *serial, *note;
        QLabel *match;
        QPushButton *use;
        QList<QCheckBox *> problems;
    };
    void refresh();
    bool absent(const Row &r) const;
    bool wrongSerial(const Row &r) const;

    QList<Row> rows;
    QStringList outside;
    int version = 0;
    QLabel *title;
    QVBoxLayout *list;
    QWidget *holder = nullptr;
    QLineEdit *extra;
    QLabel *hint;
    QPushButton *main, *skip, *camera;
};
