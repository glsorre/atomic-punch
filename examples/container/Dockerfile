# A small image with the tools that punch.toml, next to this file, asks for.
# See docs/containers.md.
FROM debian:trixie-slim

RUN apt-get update \
	&& apt-get install -y --no-install-recommends ca-certificates curl \
	&& rm -rf /var/lib/apt/lists/*

# punch installs into the home directory of the user that runs it.
ENV PATH=/root/.punch/bin:$PATH
RUN curl -fsSL -o /tmp/install.sh https://raw.githubusercontent.com/glsorre/atomic-punch/master/install.sh \
	&& sh /tmp/install.sh \
	&& rm /tmp/install.sh

COPY punch.toml /root/.punch/punch.toml
RUN punch sync
