FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/knowguard-server ./cmd/knowguard-server

FROM alpine:3.22
WORKDIR /app
COPY --from=build /out/knowguard-server /app/knowguard-server
EXPOSE 8766
ENTRYPOINT ["/app/knowguard-server"]
