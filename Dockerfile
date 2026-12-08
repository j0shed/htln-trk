FROM golang:1.27.3 AS builder


WORKDIR /app
COPY . .

RUN cd cmd/htln-trk && CGO_ENABLED=1 go build -ldflags="-w -s" -o /app/htln-trk . && chmod a+x /app/htln-trk
RUN /app/htln-trk c init /app/config.yml


FROM gcr.io/distroless/base-debian10

COPY --from=builder /app/htln-trk /app/htln-trk
#COPY --from=builder /app/config.yml /usr/local/var/htln-trk/config.yml

EXPOSE 5499 5498 8080
#ENTRYPOINT [ "/app/htln-trk" ]
CMD ["/app/htln-trk", "serve", "/usr/local/var/htln-trk/config.yml"]
