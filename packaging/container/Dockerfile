# The image of the interface, see docs/container.md. It is built by
# scripts/build-image.sh, which gives it the program of the version.
FROM alpine:3 AS system

FROM scratch
# The public authorities, for a mail server or a Proxmox VE that uses one.
COPY --from=system /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY planier /usr/bin/planier
# The assistant then only writes files: there is no systemd here.
ENV PLANIER_CONTAINER=yes
# A number that neither Linux nor systemd gives to anyone.
USER 65532:65532
EXPOSE 8443
ENTRYPOINT ["/usr/bin/planier"]
CMD ["serve", "-config", "/etc/planier/planier.json"]
