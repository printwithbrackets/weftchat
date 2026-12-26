QT += quick quickcontrols2 multimedia

CONFIG += c++17
TEMPLATE = app
TARGET = weftchat

# weft-net is built separately (`make` in the weft-net checkout). Point
# WEFT_ROOT at it to build against a copy somewhere else, and set WEFT_STATIC
# when packaging so the installed binary does not depend on the dev tree.
isEmpty(WEFT_ROOT) {
    WEFT_ROOT = $$clean_path($$PWD/../../weft-net)
}
INCLUDEPATH += $$WEFT_ROOT/include

!isEmpty(WEFT_STATIC) {
    LIBS += $$WEFT_ROOT/build/libweft_net.a
} else {
    LIBS += -L$$WEFT_ROOT/build -lweft_net
    QMAKE_RPATHDIR += $$WEFT_ROOT/build
}
LIBS += -lcrypto -lpthread -lopus -lsodium

SOURCES += \
    src/main.cpp \
    src/theme.cpp \
    src/net.cpp \
    src/audio.cpp \
    src/backend.cpp

HEADERS += \
    src/theme.h \
    src/net.h \
    src/audio.h \
    src/backend.h \
    src/voiceframe.h

RESOURCES += src/resources.qrc

# Qt 6 deprecation warnings are noisy about APIs we do not use; keep the
# build focused on our own code.
CONFIG += warn_on
