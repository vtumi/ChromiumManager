FROM ghcr.io/linuxserver/baseimage-selkies:ubuntunoble

ARG TARGETARCH

ENV TITLE=ChromiumManager
ENV DATA_DIR=/config/data
ENV PIXELFLUX_WAYLAND=false

RUN \
  echo "**** install packages ****" && \
  apt-get update && \
  apt-get install -y --no-install-recommends libgtk-3-0 libnss3 libasound2t64 tint2 desktop-file-utils fonts-noto-cjk-extra && \
  fc-cache -fv && \
  echo "**** cleanup ****" && \
  apt-get clean && \
  rm -rf \
    /config/.cache \
    /var/lib/apt/lists/* \
    /var/tmp/*

COPY ungoogled-chromium-*-${TARGETARCH}_linux.tar.gz /tmp/
RUN mkdir -p /opt/chromium && \
  tar xf /tmp/ungoogled-chromium-*-${TARGETARCH}_linux.tar.gz --strip-components=1 -C /opt/chromium && \
  rm -f /tmp/ungoogled-chromium-*.tar.gz

COPY --chmod=0755 manager-linux-${TARGETARCH} /usr/bin/manager

COPY /root /

EXPOSE 3000

VOLUME /config
