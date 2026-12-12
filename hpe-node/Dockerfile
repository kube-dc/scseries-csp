# HPE CSI Driver node image with the Dell SC Series fixes in patches/.
#
# Only /bin/csi-driver changes: it is rebuilt from the HPE csi-driver release
# with the patched vendored common-host-libs and copied onto the official
# release image, so every other file stays as HPE ships it.
ARG BASE=quay.io/hpestorage/csi-driver:v3.3.0@sha256:e58e22427b385fb57177449df303c07f11650e21a0329e8ac0cf931f3d298ece

FROM docker.io/library/golang:1.25.14@sha256:54b6b88db6fe375c6676625d87d668273f85c6d09153635d0cbba89cba7a207a AS build
ARG CSI_DRIVER_REF=v3.3.0
ARG CSI_DRIVER_COMMIT=5696b4d
WORKDIR /src
RUN git clone --quiet --branch "$CSI_DRIVER_REF" https://github.com/hpe-storage/csi-driver.git . \
 && test "$(git rev-parse --short=7 HEAD)" = "$CSI_DRIVER_COMMIT"
COPY patches/ /patches/
# The patches are made against common-host-libs; apply them to the vendored copy.
# Their unit tests run in that repository, not here.
RUN for p in /patches/common-host-libs-*.patch; do \
      git apply --directory=vendor/github.com/hpe-storage/common-host-libs --exclude='*_test.go' "$p"; \
    done \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -mod=vendor -o /out/csi-driver ./cmd/csi-driver/

FROM ${BASE}
COPY --from=build /out/csi-driver /bin/csi-driver
LABEL org.opencontainers.image.title="hpe-csi-driver (scseries-csp patched)" \
      org.opencontainers.image.source="https://github.com/kube-dc/scseries-csp" \
      org.opencontainers.image.description="HPE CSI Driver v3.3.0 with FC target-scoped rescans and Dell SC Series (Compellent) NAA serials"
