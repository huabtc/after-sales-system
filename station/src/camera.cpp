#include "camera.h"

#include "config.h"

#include <QCameraDevice>
#include <QDateTime>
#include <QDir>
#include <QMediaDevices>
#include <QVideoFrame>

constexpr int perSecond = 10; // enough to read a barcode, and light on small computers

Camera::Camera(const QString &wanted, QObject *parent) : QObject(parent), wanted(wanted)
{
    session.setVideoSink(&sink);
    connect(&sink, &QVideoSink::videoFrameChanged, this, [this](const QVideoFrame &f) {
        const qint64 now = QDateTime::currentMSecsSinceEpoch();
        if (now - lastFrame < 1000 / perSecond)
            return;
        const QImage img = f.toImage();
        if (img.isNull())
            return;
        if (lastFrame == 0)
            emit problem({});
        lastFrame = now;
        emit frame(img);
    });
    // Checks every few seconds that pictures still arrive.
    retry.setInterval(4000);
    connect(&retry, &QTimer::timeout, this, [this] {
        if (QDateTime::currentMSecsSinceEpoch() - lastFrame > 4000)
            open();
    });
    connect(&files, &QTimer::timeout, this, &Camera::nextFile);
}

void Camera::start()
{
    if (wanted.startsWith("images:")) { // to try the program without a camera
        const QDir dir(wanted.mid(7));
        for (const QString &n : dir.entryList({"*.png", "*.jpg", "*.jpeg"}, QDir::Files, QDir::Name))
            paths << dir.filePath(n);
        files.start(200);
        return;
    }
    open();
    retry.start();
}

void Camera::nextFile()
{
    if (paths.isEmpty())
        return emit problem(say("文件夹里没有图片", "The folder has no pictures"));
    // Each picture stays for three seconds.
    emit frame(QImage(paths[(at++ / 15) % paths.size()]));
}

void Camera::open()
{
    lastFrame = 0;
    camera.reset();
    QCameraDevice device;
    for (const QCameraDevice &d : QMediaDevices::videoInputs())
        if (device.isNull() && (wanted.isEmpty() || d.description().contains(wanted, Qt::CaseInsensitive) || QString::fromUtf8(d.id()) == wanted))
            device = d;
    if (device.isNull())
        return emit problem(say("没有找到摄像头，请检查连接", "No camera found. Check the cable."));
    camera = std::make_unique<QCamera>(device);
    // The sharpest picture up to 1920 pixels wide: small bars need detail.
    QCameraFormat best;
    for (const QCameraFormat &f : device.videoFormats())
        if (f.resolution().width() <= 1920 && f.maxFrameRate() >= 5
            && (best.isNull() || f.resolution().width() * f.resolution().height() > best.resolution().width() * best.resolution().height()))
            best = f;
    if (!best.isNull())
        camera->setCameraFormat(best);
    connect(camera.get(), &QCamera::errorOccurred, this, [this](QCamera::Error e, const QString &text) {
        if (e != QCamera::NoError)
            emit problem(say("摄像头出错：", "Camera error: ") + text);
    });
    session.setCamera(camera.get());
    camera->start();
}
