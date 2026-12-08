PLATFORMS := linux/amd64 linux/arm64 windows/amd64 darwin/arm64 darwin/amd64

temp = $(subst /, ,$@)
os = $(word 1, $(temp))
arch = $(word 2, $(temp))

release: $(PLATFORMS)

$(PLATFORMS):
	mkdir -p bin/$(os)-$(arch)
	mkdir -p bin/dist
	cd cmd/htln-trk && GOOS=$(os) GOARCH=$(arch) go build -o '../../bin/$(os)-$(arch)/htln-trk' .
	tar -zcvf 'bin/dist/htln-trk-$(os)-$(arch).tar.gz' 'bin/$(os)-$(arch)'

clean:
	rm -rf bin

docker-build:
	docker build -t htln-trk:0.1.0 .

docker-run: docker-build
	docker run --rm --name htln-trk htln-trk:0.1.0

all: clean release $(PLATFORMS)



.PHONY: all
