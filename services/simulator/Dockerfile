# Simulated sensors, trucks and readers of the fictitious site. Build context: repository root.
FROM python:3.15.3-slim-trixie@sha256:614f36057c9e5cc2d5e0f537d9e6986170e27bc010d05aefe969ab3e11da9f5f
ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1
COPY services/simulator/requirements.txt /tmp/requirements.txt
# pip is only needed to install: it is removed afterwards, together with the bundled wheel in
# ensurepip (pip vendors an old setuptools that image scanners flag; docs/decisoes/0008).
RUN pip install --no-cache-dir --only-binary=:all: --require-hashes -r /tmp/requirements.txt \
 && pip uninstall --yes --quiet pip \
 && rm -rf /usr/local/lib/python3.15/ensurepip /usr/local/bin/pip* /tmp/requirements.txt \
 && useradd --uid 10002 --no-create-home --shell /usr/sbin/nologin simulator
WORKDIR /app
COPY services/simulator/*.py /app/
COPY seed/warehouse.json /seed/warehouse.json
# Unit tests run in the build: the image only exists if they pass.
RUN python -m unittest -q test_physics test_yard_sim
USER 10002
# -E and -s: no PYTHON* variables, no user packages. Not -I, which would also hide the other modules of /app.
ENTRYPOINT ["python", "-E", "-s", "/app/sim.py"]
