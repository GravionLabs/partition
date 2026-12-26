# The image of the dispatcher, with the web app in it. It compiles nothing: the
# build context holds the finished binary `partition` of a release archive.
# Build it with scripts/build-image.sh (docs/container.md, "The dispatcher in a
# container").
#
# The base has the root certificates, the time zones and a user without root
# rights, and no shell. No secret, configuration or certificate of an instance
# is in the image; they are mounted.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --chmod=0755 partition /usr/local/bin/partition
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/partition"]
