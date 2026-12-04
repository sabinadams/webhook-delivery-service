FROM golang:1.27-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/app ./cmd/app \
	&& CGO_ENABLED=0 go build -o /out/migrate ./cmd/migrate \
	&& CGO_ENABLED=0 go build -o /out/relay ./cmd/outbox-relay \
	&& CGO_ENABLED=0 go build -o /out/worker ./cmd/delivery-worker

FROM alpine:3.22

WORKDIR /app
COPY --from=build /out/app /out/migrate /out/relay /out/worker /usr/local/bin/
COPY db ./db
EXPOSE 8080
ENTRYPOINT ["sh", "-c", "migrate up && exec app"]
