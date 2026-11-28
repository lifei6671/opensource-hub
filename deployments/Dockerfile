FROM node:24.19.0-bookworm-slim@sha256:a9f5f7c91a432850b2a8a7797adf5eadb6c733ceed61167806cee7ea7fbc29df AS frontend
RUN npm install --global pnpm@12.5.1
WORKDIR /frontend
COPY web/admin/package.json web/admin/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/admin/ ./
COPY web/site/templates/ /site/templates/
RUN pnpm build

FROM golang:1.27.4-trixie@sha256:430985542100b871e108ccc00e8dcc5eef08ca14ee5825e98ebf563d8ffec4ee AS build
RUN apt-get update && apt-get install -y --no-install-recommends g++ ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /frontend/dist ./web/admin/dist
COPY --from=frontend /site/dist ./web/site/dist
ENV CGO_ENABLED=1
RUN go test -tags 'sqlite_fts5 nomsgpack' ./... && \
    go build -tags 'sqlite_fts5 nomsgpack' -trimpath -o /out/server ./cmd/server && \
    go build -tags 'sqlite_fts5 nomsgpack' -trimpath -ldflags '-X main.version=p2-security' -o /out/ops ./cmd/ops && \
    mkdir /out/dict && cp /go/pkg/mod/github.com/yanyiwu/gojieba@v1.4.7/deps/cppjieba/dict/*.utf8 /out/dict/

FROM golang:1.27.4-trixie@sha256:430985542100b871e108ccc00e8dcc5eef08ca14ee5825e98ebf563d8ffec4ee AS litestream
# Separate tool module keeps audited dependency upgrades out of the app graph.
WORKDIR /tool
COPY tools/litestream/go.mod tools/litestream/go.sum ./
RUN go mod download && go mod verify && \
    groupadd --gid 10001 toolbuild && useradd --uid 10001 --gid toolbuild --create-home toolbuild && \
    mkdir /out && chown toolbuild:toolbuild /out && chown -R toolbuild:toolbuild /go/pkg/mod
# The upstream permission-denied test must run without root's DAC override.
COPY tools/litestream/sqlite_test.go ./
USER 10001:10001
ENV GOCACHE=/tmp/litestream-go-cache
RUN go test -mod=readonly -v . && \
    go test -mod=readonly -short -tags 'osusergo netgo sqlite_omit_load_extension' github.com/benbjohnson/litestream github.com/benbjohnson/litestream/file github.com/benbjohnson/litestream/s3 github.com/benbjohnson/litestream/cmd/litestream && \
    go mod verify && \
    go build -mod=readonly -tags 'osusergo netgo sqlite_omit_load_extension' -ldflags '-s -w -X main.Version=0.5.18' -o /out/litestream github.com/benbjohnson/litestream/cmd/litestream

FROM debian:13.8-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
RUN apt-get update && apt-get upgrade -y && apt-get install -y --no-install-recommends ca-certificates libstdc++6 && rm -rf /var/lib/apt/lists/* && \
    groupadd --gid 10001 hub && useradd --uid 10001 --gid hub --no-create-home hub && \
    mkdir /data && chown hub:hub /data
COPY --from=build /out/server /out/ops /usr/local/bin/
COPY --from=build /out/dict /opt/hub/dict/
COPY --from=litestream /out/litestream /usr/local/bin/litestream
ENV APP_ADDR=0.0.0.0:8080 SQLITE_PATH=/data/app.db JIEBA_DICT_DIR=/opt/hub/dict
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s CMD ["ops", "healthcheck"]
ENTRYPOINT ["server"]
