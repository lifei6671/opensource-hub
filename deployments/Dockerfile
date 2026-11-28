FROM node:24.19.0-bookworm-slim@sha256:a9f5f7c91a432850b2a8a7797adf5eadb6c733ceed61167806cee7ea7fbc29df AS frontend
RUN npm install --global pnpm@12.5.1
WORKDIR /frontend
COPY web/admin/package.json web/admin/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/admin/ ./
COPY web/site/templates/ /site/templates/
RUN pnpm build

FROM golang:1.27.1-bookworm@sha256:8d48e12ec56735e9358640898b9d9b9fcca110612ed8a5567438c0a1baa24e66 AS build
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
    go build -tags 'sqlite_fts5 nomsgpack' -trimpath -ldflags '-X main.version=p2-operations' -o /out/ops ./cmd/ops && \
    mkdir /out/dict && cp /go/pkg/mod/github.com/yanyiwu/gojieba@v1.4.7/deps/cppjieba/dict/*.utf8 /out/dict/

FROM litestream/litestream:0.5.18@sha256:513bff62a88fc0c86c73d27333c41c54c89fe890a7c32a551600adff9309b11b AS litestream

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates libstdc++6 && rm -rf /var/lib/apt/lists/* && \
    groupadd --gid 10001 hub && useradd --uid 10001 --gid hub --no-create-home hub && \
    mkdir /data && chown hub:hub /data
COPY --from=build /out/server /out/ops /usr/local/bin/
COPY --from=build /out/dict /opt/hub/dict/
COPY --from=litestream /usr/local/bin/litestream /usr/local/bin/litestream
ENV APP_ADDR=0.0.0.0:8080 SQLITE_PATH=/data/app.db JIEBA_DICT_DIR=/opt/hub/dict
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s CMD ["ops", "healthcheck"]
ENTRYPOINT ["server"]
