FROM scratch AS data-folder
WORKDIR /data

FROM gcr.io/distroless/static-debian13:nonroot
ARG TARGETPLATFORM
COPY --from=data-folder --chown=65532:65532 --chmod=0700 /data /data
COPY $TARGETPLATFORM/gh-pipeline /usr/bin/gh-pipeline
USER 65532:65532
ENV GH_PIPELINE_DATA=/data \
    GH_PIPELINE_LISTEN=:8080
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/bin/gh-pipeline", "serve"]
