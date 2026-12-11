FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/eolaudit ./cmd/eolaudit

FROM alpine:3.20
RUN adduser -D eolaudit
COPY --from=build /out/eolaudit /usr/local/bin/eolaudit
USER eolaudit
ENTRYPOINT ["eolaudit"]
