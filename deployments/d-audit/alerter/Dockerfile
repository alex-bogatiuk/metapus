# D_audit alerter (P001 S6). Reads the Vault audit log on stdin; the shell
# image runs `tail -F <log> | alerter …`.
FROM golang:1.27.5-alpine3.24@sha256:b06f2e2c1335c73a9a528db388690cf5190e2d93d1352bfe962ddd2cfc21b968 AS builder
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /bin/alerter .

FROM alpine:3.21@sha256:48b0309ca019d89d40f670aa1bc06e426dc0931948452e8491e3d65087abc07d
COPY LICENSE /usr/share/licenses/metapus/LICENSE
COPY --from=builder /bin/alerter /usr/local/bin/alerter
USER 65532:65532
ENTRYPOINT ["sh", "-c"]
