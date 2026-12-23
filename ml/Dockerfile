# Training of the early-warning model (docs/decisoes/0021-modelo-de-alerta-antecipado.md). Build context: repository root.
#   docker build -f ml/Dockerfile -t torre/ml:local .
# The training data comes from the simulator's own physics (services/simulator/sim.py). The generator's tests
# run inside the build: the image only exists if they pass.
FROM python:3.14.11-slim-trixie@sha256:6d1ef73b35eb9aa9e2e268517bc82e2e8ec7a74dbac397b46c70b020331084d0
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 MPLCONFIGDIR=/tmp/matplotlib
COPY ml/requirements.txt /tmp/requirements.txt
RUN pip install --no-cache-dir --only-binary=:all: -r /tmp/requirements.txt
WORKDIR /ml
COPY services/simulator/sim.py /ml/sim.py
COPY ml/excursion_data.py ml/train.py ml/test_data.py /ml/
RUN python -m pytest -q -p no:cacheprovider test_data.py
USER 65532:65532
ENTRYPOINT ["python", "train.py"]
