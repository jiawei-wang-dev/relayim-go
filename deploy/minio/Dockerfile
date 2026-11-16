# syntax=docker/dockerfile:1.7
# Original release commits, retained after the upstream registry images became unavailable.
FROM golang:1.24.10-alpine3.22 AS server-build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
RUN --mount=type=cache,target=/root/.cache/go-build \
    go install github.com/minio/minio@f19c534b9f457773dcd043d977433e1a71525c3b \
    && mkdir /out && cp /go/pkg/mod/github.com/minio/minio@*/LICENSE /out/LICENSE

FROM golang:1.24.10-alpine3.22 AS client-build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
RUN --mount=type=cache,target=/root/.cache/go-build \
    go install github.com/minio/mc@1e78af443bf0443eb177f26421fe081f08d83dc5 \
    && mkdir /out && cp /go/pkg/mod/github.com/minio/mc@*/LICENSE /out/LICENSE

FROM alpine:3.22.1 AS base
RUN apk add --no-cache ca-certificates curl tzdata

FROM base AS server
RUN addgroup -S minio && adduser -S -D -H -G minio minio \
    && mkdir /data && chown minio:minio /data
COPY --from=server-build /go/bin/minio /usr/local/bin/minio
COPY --from=server-build /out/LICENSE /licenses/minio/LICENSE
USER minio:minio
ENTRYPOINT ["minio"]

FROM base AS client
COPY --from=client-build /go/bin/mc /usr/local/bin/mc
COPY --from=client-build /out/LICENSE /licenses/mc/LICENSE
ENTRYPOINT ["mc"]
