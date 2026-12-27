#include "config.h"

#include <QFile>
#include <QJsonDocument>
#include <QJsonObject>

static bool useEn = false;
void useEnglish(bool on) { useEn = on; }
bool english() { return useEn; }
QString say(const char *zh, const char *en) { return QString::fromUtf8(useEn ? en : zh); }

QString Config::load(const QString &path, Config &out)
{
    QFile f(path);
    if (!f.open(QIODevice::ReadOnly))
        return path + ": " + f.errorString() + "\n复制 station.example.json 为 station.json 并填写。\nCopy station.example.json to station.json and fill it in.";
    QJsonParseError bad;
    const QJsonObject o = QJsonDocument::fromJson(f.readAll(), &bad).object();
    if (bad.error != QJsonParseError::NoError)
        return path + ": " + bad.errorString();

    useEnglish(o["language"].toString() == "en");
    out.server = QUrl(o["server"].toString());
    out.token = o["token"].toString().trimmed();
    out.camera = o["camera"].toString();
    const QJsonObject p = o["printer"].toObject();
    PrinterConfig &pr = out.printer;
    pr.language = p["language"].toString(pr.language).toLower();
    pr.device = p["device"].toString();
    pr.address = p["address"].toString();
    pr.queue = p["queue"].toString();
    pr.widthMm = p["width_mm"].toInt(pr.widthMm);
    pr.heightMm = p["height_mm"].toInt(pr.heightMm);
    pr.dpi = p["dpi"].toInt(pr.dpi);

    const QString host = out.server.host();
    const bool local = host == "localhost" || host == "127.0.0.1" || host == "::1";
    if (out.server.scheme() != "https" && !(out.server.scheme() == "http" && local))
        return path + ": " + say("server 必须是 https 地址", "server must be an https address");
    if (out.token.isEmpty())
        return path + ": " + say("请填写 token，在后台“扫描台”页面新增扫描台时会显示一次", "token is empty; the admin site shows it once when you add a station");
    if (pr.language != "zpl" && pr.language != "tspl")
        return path + ": " + say("printer.language 只能是 zpl 或 tspl", "printer.language must be zpl or tspl");
    if (pr.widthMm < 40 || pr.widthMm > 220 || pr.heightMm < 30 || pr.heightMm > 320 || pr.dpi < 150 || pr.dpi > 610)
        return path + ": " + say("标签尺寸或 dpi 不正确", "the label size or dpi is out of range");
    return {};
}
