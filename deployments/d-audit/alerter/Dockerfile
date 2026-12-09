# D_audit alerter (P001 S6). Reads the Vault audit log on stdin; the shell
# image runs `tail -F <log> | alerter …`.
FROM golang:1.27-alpine@sha256:4c9fe60190a2a3350ddc51de80d0224b8a6698d12bdfc999fee45ea9d6c46dbc AS builder
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /bin/alerter .

FROM alpine:3.21@sha256:48b0309ca019d89d40f670aa1bc06e426dc0931948452e8491e3d65087abc07d
COPY --from=builder /bin/alerter /usr/local/bin/alerter
USER 65532:65532
ENTRYPOINT ["sh", "-c"]
