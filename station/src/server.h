#pragma once

#include "config.h"

#include <QImage>
#include <QJsonObject>
#include <QNetworkAccessManager>
#include <functional>

// Talks to the after-sales server with the station's token.
class Server : public QObject {
    Q_OBJECT
public:
    // error is empty on success, else a code from the server or "offline".
    using Done = std::function<void(const QString &error, const QJsonObject &answer)>;

    Server(const Config &config, QObject *parent = nullptr);
    void station(Done done);
    void scan(const QStringList &codes, bool confirmed, Done done);
    void printed(qint64 parcel, Done done);
    void check(qint64 parcel, const QJsonObject &result, Done done);
    void photo(qint64 parcel, const QImage &image, Done done);

private:
    QNetworkRequest request(const QString &path) const;
    void post(const QString &path, const QJsonObject &body, Done done);
    void finish(QNetworkReply *reply, Done done);

    QNetworkAccessManager net;
    QUrl base;
    QByteArray token;
};

QString errorText(const QString &code);
