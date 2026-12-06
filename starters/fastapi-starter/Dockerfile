FROM python:3.13-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1

WORKDIR /srv
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
COPY src/app ./app

USER 10001:10001
EXPOSE 8000
# app.serve binds "::" port 8000 with IPV6_V6ONLY=0 (dual stack)
CMD ["python", "-m", "app.serve"]
