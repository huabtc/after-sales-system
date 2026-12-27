#pragma once

#include "camera.h"
#include "checkpage.h"
#include "config.h"
#include "label.h"
#include "reader.h"
#include "server.h"

#include <QElapsedTimer>
#include <QThread>
#include <QWidget>

class QLabel;
class QLineEdit;
class QPushButton;
class QStackedWidget;

// Shows the camera picture, scaled to fit.
class Preview : public QWidget {
public:
    using QWidget::QWidget;
    void set(const QImage &i) { image = i; update(); }
    const QImage &picture() const { return image; }
protected:
    void paintEvent(QPaintEvent *) override;
private:
    QImage image;
};

class Window : public QWidget {
    Q_OBJECT
public:
    explicit Window(const Config &config);
    ~Window() override;
    void start();
    void seen(const QStringList &codes); // barcodes in the latest picture
signals:
    void toRead(const QImage &image);

private:
    enum Tone { Calm, Good, Warn, Bad };
    void hello();
    void scan(const QStringList &codes, bool confirmed);
    void scanned(const QJsonObject &answer, const QStringList &codes);
    void print();
    void finishCheck();
    void takePhoto();
    void say_(Tone tone, const QString &headline, const QString &detail = {});
    void ready();

    Config config;
    Server server;
    Camera camera;
    QThread thread;
    Reader reader;
    Gate gate;
    QElapsedTimer clock;
    bool reading = false, busy = false;

    qint64 parcel = 0; // the one on screen
    qint64 finished = 0; // the one just checked, whose label may still pass the camera
    Label label;
    QString unsure;

    Preview *preview;
    QLabel *place, *trouble, *headline, *detail, *notice;
    QLineEdit *manual;
    QStackedWidget *pages;
    QWidget *message;
    CheckPage *check;
    QPushButton *yes, *no, *again, *photo;
};
