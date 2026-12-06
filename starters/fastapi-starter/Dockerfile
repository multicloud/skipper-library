FROM python:3.13-slim@sha256:168d3a5d10f2152f8e8d77b6843ac82c22a846cfefeef7afdf9aa630404e82a7

LABEL org.opencontainers.image.source="https://github.com/multicloud/skipper-library" \
      org.opencontainers.image.licenses="Apache-2.0"

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1

WORKDIR /srv
COPY requirements.txt .
# Patch the base's OS packages, install the pinned requirements, then drop pip: the runtime does not need it.
RUN apt-get update \
 && apt-get -y --no-install-recommends upgrade \
 && rm -rf /var/lib/apt/lists/* \
 && pip install --no-cache-dir -r requirements.txt \
 && pip uninstall -y pip
COPY src/app ./app

USER 10001:10001
EXPOSE 8000
# app.serve binds "::" port 8000 with IPV6_V6ONLY=0 (dual stack)
CMD ["python", "-m", "app.serve"]
