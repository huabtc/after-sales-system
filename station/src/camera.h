#pragma once

#include <QCamera>
#include <QImage>
#include <QMediaCaptureSession>
#include <QObject>
#include <QStringList>
#include <QTimer>
#include <QVideoSink>
#include <memory>


// Delivers pictures from the camera, and finds it again after it was unplugged.
class Camera : public QObject {
    Q_OBJECT
public:
    explicit Camera(const QString &wanted, QObject *parent = nullptr);
    void start();
signals:
    void frame(const QImage &image);
    void problem(const QString &text); // empty once it works again
private:
    void open();
    void nextFile();

    QString wanted;
    QMediaCaptureSession session;
    QVideoSink sink;
    std::unique_ptr<QCamera> camera;
    QTimer retry, files;
    QStringList paths;
    qsizetype at = 0;
    qint64 lastFrame = 0;
};
