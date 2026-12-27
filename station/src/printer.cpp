#include "printer.h"

#include <QProcess>
#include <QTcpSocket>
#include <cerrno>
#include <cstring>
#include <fcntl.h>
#include <poll.h>
#include <unistd.h>

// A printer that is off or out of labels stops taking data, so waiting has an end.
static QString toDevice(const QString &path, const QByteArray &data)
{
    const int fd = ::open(path.toLocal8Bit().constData(), O_WRONLY | O_NONBLOCK | O_NOCTTY);
    if (fd < 0)
        return path + ": " + QString::fromLocal8Bit(std::strerror(errno));
    QString error;
    for (qsizetype at = 0; at < data.size() && error.isEmpty();) {
        const ssize_t n = ::write(fd, data.constData() + at, size_t(data.size() - at));
        if (n > 0) {
            at += n;
        } else if (n < 0 && errno != EAGAIN && errno != EINTR) {
            error = path + ": " + QString::fromLocal8Bit(std::strerror(errno));
        } else {
            pollfd p{fd, POLLOUT, 0};
            if (::poll(&p, 1, 8000) == 0)
                error = say("打印机没有反应，请检查电源和标签纸", "The printer does not answer. Check its power and labels.");
        }
    }
    if (::close(fd) != 0 && error.isEmpty())
        error = path + ": " + QString::fromLocal8Bit(std::strerror(errno));
    return error;
}

static QString toNetwork(const QString &address, const QByteArray &data)
{
    const QUrl u("tcp://" + address);
    QTcpSocket s;
    s.connectToHost(u.host(), quint16(u.port(9100)));
    if (!s.waitForConnected(5000))
        return address + ": " + s.errorString();
    s.write(data);
    while (s.bytesToWrite() > 0)
        if (!s.waitForBytesWritten(8000))
            return address + ": " + s.errorString();
    s.disconnectFromHost();
    if (s.state() != QAbstractSocket::UnconnectedState)
        s.waitForDisconnected(5000);
    return {};
}

static QString toQueue(const QString &queue, const QByteArray &data)
{
    QProcess lp;
    lp.start("lp", {"-d", queue, "-o", "raw"});
    if (!lp.waitForStarted(5000))
        return "lp: " + lp.errorString();
    lp.write(data);
    lp.closeWriteChannel();
    if (!lp.waitForFinished(10000))
        return "lp: " + lp.errorString();
    return lp.exitCode() == 0 ? QString() : QString::fromLocal8Bit(lp.readAllStandardError()).trimmed();
}

QString printLabel(const Label &label, const PrinterConfig &pr)
{
    const QImage img = drawLabel(label, pr);
    const QByteArray data = pr.language == "tspl" ? toTspl(img, pr) : toZpl(img);
    if (!pr.queue.isEmpty())
        return toQueue(pr.queue, data);
    if (!pr.address.isEmpty())
        return toNetwork(pr.address, data);
    if (!pr.device.isEmpty())
        return toDevice(pr.device, data);
    return say("没有设置打印机", "No printer is set up");
}
