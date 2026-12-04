# Planet Kick: pure-Go build (modernc.org/sqlite, no cgo), static binary on scratch.
FROM golang:1.27-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal/ internal/
COPY web/ web/
RUN CGO_ENABLED=0 go build -trimpath -o /planetkick .

FROM scratch
COPY --from=build /planetkick /planetkick
COPY --from=build /app/web /web
EXPOSE 8080
# The sqlite file lives on /data so compose can persist it in a volume.
ENTRYPOINT ["/planetkick"]
CMD ["-addr", ":8080", "-web", "/web", "-db", "/data/planetkick.db"]
