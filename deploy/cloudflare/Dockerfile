# Pursae on Cloudflare Containers: the published image, Litestream, and the start script.
# Guide and limits: docs/developer/getting-started/deploy.md#cloudflare
# PURSAE_IMAGE: another build of the image (a pinned release, or a local one for testing). The default
# follows the latest release on purpose: a redeploy is how a new release arrives here, and the image
# is ours (its digest is known only once CI published it, after the release was tagged).
ARG PURSAE_IMAGE=ghcr.io/pursae/pursae:latest
# A third-party image: pinned by digest, so a moved tag cannot change what the container runs.
FROM litestream/litestream:0.5.19@sha256:d079dc4d93507f3ac8c7b6a34ede85433056002eacc463f401dc5624e7fff25c AS litestream

FROM ${PURSAE_IMAGE}
COPY --from=litestream /usr/local/bin/litestream /usr/local/bin/litestream
COPY litestream.yml /etc/litestream.yml
COPY --chmod=755 entrypoint.sh /usr/local/bin/pursae-cloudflare
# The binary runs from the image (a core update could not outlive the container: redeploy instead), and
# the container is reached only through the Worker in src/index.ts, so its X-Forwarded-* are trusted.
ENV PURSAE_UPLOADS_DIR=/data/uploads \
	PURSAE_BIN_DIR= \
	WPGO_BIN_DIR= \
	PURSAE_TRUSTED_PROXIES=0.0.0.0/0,::/0
ENTRYPOINT ["/usr/local/bin/pursae-cloudflare"]
CMD []
