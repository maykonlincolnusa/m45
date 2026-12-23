# Test runner: contract, seed, infrastructure and (later) acceptance tests. Runs as non-root, read-only.
FROM python:3.15.3-slim-trixie@sha256:614f36057c9e5cc2d5e0f537d9e6986170e27bc010d05aefe969ab3e11da9f5f
ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1
COPY requirements.txt /tmp/requirements.txt
RUN pip install --no-cache-dir --only-binary=:all: -r /tmp/requirements.txt \
 && useradd --uid 10001 --no-create-home --shell /usr/sbin/nologin tester
WORKDIR /work
COPY pytest.ini /work/pytest.ini
COPY base /work/base
COPY acceptance /work/acceptance
COPY security /work/security
COPY web /work/web
COPY load /work/load
USER 10001
ENTRYPOINT ["python", "-m", "pytest", "-p", "no:cacheprovider"]
CMD ["-m", "static"]
