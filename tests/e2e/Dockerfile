# Browser test of the panel (acceptance test 1, the full scene) and the demonstration video.
# Official Playwright image (Chromium included), pinned by digest; the Python package at the same version.
FROM mcr.microsoft.com/playwright/python:v1.66.1-noble@sha256:1d5f6a9023d01cfbde83df74ac04bd7993bdde2ca3533ae78d1d06db8a2bc9f2
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 PYTHONDONTWRITEBYTECODE=1 PLAYWRIGHT_BROWSERS_PATH=/ms-playwright
RUN pip install --no-cache-dir --break-system-packages playwright==1.66.1 pytest==9.2.0
WORKDIR /e2e
COPY pytest.ini forward.py test_scene.py /e2e/
USER pwuser
ENTRYPOINT ["python3", "-m", "pytest", "-p", "no:cacheprovider"]
CMD ["-m", "scene", "-s"]
