FROM gcr.io/distroless/static-debian12:nonroot
ARG TARGETPLATFORM
COPY $TARGETPLATFORM/kubectl-pvc /usr/bin/kubectl-pvc
ENTRYPOINT ["/usr/bin/kubectl-pvc"]
