QT += testlib

CONFIG += c++17 console testcase
CONFIG -= app_bundle

TEMPLATE = app
TARGET = voiceframe_tests

INCLUDEPATH += ../src

SOURCES += voiceframe_tests.cpp

HEADERS += ../src/voiceframe.h
