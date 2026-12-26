FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /gateway . && mkdir /data

FROM scratch
# For the requests to Mojang
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /gateway /gateway
COPY --from=build --chown=10001 /data /data
USER 10001
# config.json and player-list.txt
VOLUME /data
EXPOSE 25580
ENTRYPOINT ["/gateway", "/data"]
