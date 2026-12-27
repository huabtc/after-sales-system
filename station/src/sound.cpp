#include "sound.h"

#include <QCoreApplication>
#include <QDataStream>
#include <QSoundEffect>
#include <QTemporaryFile>
#include <QUrl>
#include <cmath>

// Makes a short tone, so no sound files have to be installed.
static QSoundEffect *tone(double hz, int beeps)
{
    constexpr int rate = 22050, on = rate / 8, gap = rate / 16;
    auto *f = new QTemporaryFile(qApp);
    f->setFileTemplate(f->fileTemplate() + ".wav");
    if (!f->open())
        return nullptr;
    const int samples = beeps * (on + gap);
    QDataStream s(f);
    s.setByteOrder(QDataStream::LittleEndian);
    s.writeRawData("RIFF", 4);
    s << quint32(36 + samples * 2);
    s.writeRawData("WAVEfmt ", 8);
    s << quint32(16) << quint16(1) << quint16(1) << quint32(rate) << quint32(rate * 2) << quint16(2) << quint16(16);
    s.writeRawData("data", 4);
    s << quint32(samples * 2);
    for (int i = 0; i < samples; ++i)
        s << qint16(i % (on + gap) < on ? 14000 * std::sin(2 * M_PI * hz * i / rate) : 0);
    f->flush();
    auto *e = new QSoundEffect(qApp);
    e->setSource(QUrl::fromLocalFile(f->fileName()));
    return e;
}

void playGood()
{
    static QSoundEffect *e = tone(1320, 1);
    if (e)
        e->play();
}

void playAttention()
{
    static QSoundEffect *e = tone(440, 3);
    if (e)
        e->play();
}
