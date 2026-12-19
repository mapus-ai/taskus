# Runtime image only. The binary is built by CI (a release per commit) and
# checked against SHA256SUMS by stand.sh before it gets here: there is no
# compiler on the server.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --chmod=0555 taskus-linux-amd64 /taskus
USER 65532:65532
ENTRYPOINT ["/taskus", "-config", "/config/config.yml"]
