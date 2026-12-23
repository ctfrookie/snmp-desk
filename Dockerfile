FROM node:22-alpine AS frontend
WORKDIR /workspace/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.23-alpine AS builder
WORKDIR /workspace
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
COPY --from=frontend /workspace/frontend/dist ./frontend/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/snmpdesk .

FROM alpine:3.21
RUN addgroup -S app && adduser -S -G app app && mkdir -p /data && chown app:app /data
WORKDIR /app
COPY --from=builder /out/snmpdesk /usr/local/bin/snmpdesk
USER app
EXPOSE 8080/tcp
EXPOSE 1162/udp
ENV SNMPTEST_ADDR=0.0.0.0:8080
ENTRYPOINT ["/usr/local/bin/snmpdesk"]
