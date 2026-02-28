FROM golang:1.21-alpine AS builder
WORKDIR /app
COPY . .
RUN go build -o gateway .

FROM alpine:latest
WORKDIR /root/
COPY --from=builder /app/gateway .
EXPOSE 8080
CMD ["./gateway"]