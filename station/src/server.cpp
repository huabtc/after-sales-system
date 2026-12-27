#include "server.h"

#include <QBuffer>
#include <QHttpMultiPart>
#include <QJsonArray>
#include <QJsonDocument>
#include <QNetworkReply>

Server::Server(const Config &c, QObject *parent) : QObject(parent), base(c.server), token("Bearer " + c.token.toUtf8()) {}

QNetworkRequest Server::request(const QString &path) const
{
    QUrl u = base;
    u.setPath("/api/station" + path);
    QNetworkRequest r(u);
    r.setRawHeader("Authorization", token);
    r.setTransferTimeout(15000);
    // The token must not follow a redirect to another address.
    r.setAttribute(QNetworkRequest::RedirectPolicyAttribute, QNetworkRequest::SameOriginRedirectPolicy);
    return r;
}

void Server::finish(QNetworkReply *reply, Done done)
{
    connect(reply, &QNetworkReply::finished, this, [reply, done] {
        reply->deleteLater();
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QJsonObject o = QJsonDocument::fromJson(reply->readAll()).object();
        if (status >= 200 && status < 300)
            return done({}, o);
        done(status == 0 ? "offline" : o["code"].toString("internal"), o);
    });
}

void Server::post(const QString &path, const QJsonObject &body, Done done)
{
    QNetworkRequest r = request(path);
    r.setHeader(QNetworkRequest::ContentTypeHeader, "application/json");
    finish(net.post(r, QJsonDocument(body).toJson(QJsonDocument::Compact)), done);
}

void Server::station(Done done) { finish(net.get(request({})), done); }

void Server::scan(const QStringList &codes, bool confirmed, Done done)
{
    post("/scan", {{"codes", QJsonArray::fromStringList(codes)}, {"confirmed", confirmed}}, done);
}

void Server::printed(qint64 parcel, Done done) { post(QString("/parcels/%1/printed").arg(parcel), {}, done); }

void Server::check(qint64 parcel, const QJsonObject &result, Done done) { post(QString("/parcels/%1/check").arg(parcel), result, done); }

void Server::photo(qint64 parcel, const QImage &image, Done done)
{
    QByteArray data;
    QBuffer buffer(&data);
    image.save(&buffer, "JPG", 88);
    auto *form = new QHttpMultiPart(QHttpMultiPart::FormDataType);
    QHttpPart part;
    part.setHeader(QNetworkRequest::ContentTypeHeader, "image/jpeg");
    part.setHeader(QNetworkRequest::ContentDispositionHeader, "form-data; name=\"file\"; filename=\"parcel.jpg\"");
    part.setBody(data);
    form->append(part);
    QNetworkReply *reply = net.post(request(QString("/parcels/%1/photos").arg(parcel)), form);
    form->setParent(reply);
    finish(reply, done);
}

QString errorText(const QString &code)
{
    if (code == "offline")
        return say("连不上服务器，请检查网络后重新扫描", "Cannot reach the server. Check the network, then scan again.");
    if (code == "unauthorized")
        return say("服务器不认这个扫描台：它已停用，或负责人的账号已停用", "The server refused this station: it is switched off, or the account behind it is.");
    if (code == "forbidden")
        return say("负责人的账号没有收货权限", "The account behind this station may not receive parcels");
    if (code == "return_not_approved")
        return say("退货单还没有审批，请先在后台审批，再确认收货", "The return is not approved yet. Approve it on the admin site first.");
    if (code == "stale" || code == "not_allowed_now")
        return say("这个包裹刚被别人处理过，请重新扫描", "Somebody else just handled this parcel. Scan it again.");
    if (code == "required")
        return say("还有内容没有填写", "Something is still empty");
    return say("服务器出错，请重试", "The server had a problem. Try again.") + " (" + code + ")";
}
