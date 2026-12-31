# TensorBoard alone (no TensorFlow), for the report of the operation and for the curves of the early-warning
# model. The versions are the ones of ml/requirements.txt. Build context: repository root.
# The tests of the exporter run inside the build: the image only exists if they pass.
FROM python:3.14.11-slim-trixie@sha256:6d1ef73b35eb9aa9e2e268517bc82e2e8ec7a74dbac397b46c70b020331084d0
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
COPY ml/requirements.txt /tmp/requirements.txt
RUN pip install --no-cache-dir --only-binary=:all: -c /tmp/requirements.txt tensorboard pytest
WORKDIR /report
COPY tools/report/export.py tools/report/test_export.py /report/
RUN python -m pytest -q -p no:cacheprovider test_export.py
USER 65532:65532
ENTRYPOINT ["python", "export.py"]
