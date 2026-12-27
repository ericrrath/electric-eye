FROM golang:1.27 AS build

WORKDIR /root/go/src/github.com/ericrrath/electric-eye

COPY . .

ENV CGO_ENABLED=0
ENV GOOS=linux
RUN go build \
    -o /usr/bin/electric-eye \
    -a \
    -ldflags '-extldflags "-static"' \
    cmd/electric-eye/main.go

FROM scratch

COPY --from=build /usr/bin/electric-eye /usr/bin/electric-eye

USER 65534

ENTRYPOINT ["/usr/bin/electric-eye"]
