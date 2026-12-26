FROM --platform=$BUILDPLATFORM golang:1.26.12-trixie AS build
WORKDIR /src/pshell
# Match the desktop release pin without requiring a sibling checkout.
COPY .github/workflows/tests.yml /src/tests.yml
RUN ref=$(sed -n 's/^  VIVA_REF: *//p' /src/tests.yml) && \
    echo "$ref" | grep -qxE '[a-f0-9]{40}' && \
    git init -q ../viva && \
    git -C ../viva fetch --depth=1 https://github.com/vivaui/viva.git "$ref" && \
    git -C ../viva checkout -q --detach "$ref" && \
    test "$(git -C ../viva rev-parse HEAD)" = "$ref"
COPY go.mod go.sum ./
COPY third_party/ third_party/
RUN go mod download
COPY assets/ assets/
COPY internal/ internal/
COPY cmd/pshell/ cmd/pshell/
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -mod=readonly \
    -trimpath -buildvcs=false -ldflags="-s -w" -o /out/pshell ./cmd/pshell

FROM debian:trixie-slim
LABEL org.opencontainers.image.source="https://github.com/aimdotsh/pshell" \
      org.opencontainers.image.description="Single-user pshell desktop for browser access"
RUN apt-get update && apt-get install -y --no-install-recommends \
      apache2-utils ca-certificates curl dbus-x11 fonts-dejavu-core fonts-noto-cjk \
      libasound2t64 libgtk-3-0t64 libxcb-cursor0 libxcb-randr0 libxcb-shape0 \
      libxcb-sync1 libxcb-xfixes0 libxcb-xinput0 nginx-light novnc openbox \
      tigervnc-standalone-server tini websockify x11-utils xauth && \
    rm -rf /var/lib/apt/lists/* && \
    useradd --uid 10001 --home-dir /data --shell /bin/bash pshell && \
    install -d -o pshell -g pshell -m 700 /data && \
    install -d -m 1777 /tmp/.X11-unix
COPY LICENSE NOTICE THIRD_PARTY_NOTICES.md /usr/share/doc/pshell/
COPY deploy/docker/nginx.conf /etc/nginx/pshell.conf
COPY --chmod=755 deploy/docker/entrypoint.sh /usr/local/bin/start-pshell
COPY --from=build /out/pshell /usr/local/bin/pshell
ENV HOME=/data PSHELL_DATA_DIR=/data/pshell DISPLAY=:99 XDG_RUNTIME_DIR=/tmp/pshell
ENV XAUTHORITY=/tmp/pshell/Xauthority
WORKDIR /data
USER 10001:10001
EXPOSE 8090
HEALTHCHECK --interval=20s --timeout=5s --start-period=30s --retries=3 \
  CMD xdpyinfo >/dev/null && curl -fsS --max-time 3 http://127.0.0.1:8090/healthz || exit 1
ENTRYPOINT ["/usr/bin/tini", "-g", "--", "/usr/local/bin/start-pshell"]
