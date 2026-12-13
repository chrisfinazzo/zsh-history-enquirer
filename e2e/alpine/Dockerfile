FROM alpine:3

RUN apk add --no-cache \
        ca-certificates \
        ncurses-terminfo \
        ncurses-terminfo-base \
        zsh \
    && adduser -D -s /bin/zsh tester \
    && mkdir -p /e2e/artifacts \
    && chown -R tester:tester /e2e

ENV LANG=C.UTF-8 \
    LC_ALL=C.UTF-8 \
    TERM=xterm-256color

WORKDIR /home/tester
USER tester
