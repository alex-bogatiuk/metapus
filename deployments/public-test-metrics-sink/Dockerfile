FROM golang:1.27.5-alpine3.24@sha256:b06f2e2c1335c73a9a528db388690cf5190e2d93d1352bfe962ddd2cfc21b968 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/public-test-metrics-sink ./cmd/public-test-metrics-sink
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /public-test-metrics-sink ./cmd/public-test-metrics-sink

FROM gcr.io/distroless/static-debian12@sha256:a9fcaedd4c9b59e12dd65d954f0b5044f19b0647a8a3712e77205df9e7b102cd
COPY LICENSE NOTICE /usr/share/licenses/metapus/
COPY --from=build /public-test-metrics-sink /public-test-metrics-sink
USER 65532:65532
EXPOSE 4317
ENTRYPOINT ["/public-test-metrics-sink"]
