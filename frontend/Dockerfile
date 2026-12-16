FROM node:22-bookworm-slim

WORKDIR /app

# La site key pública de Turnstile se incrusta en el bundle en tiempo de build.
ARG VITE_TURNSTILE_SITE_KEY=1x00000000000000000000AA
ENV VITE_TURNSTILE_SITE_KEY=$VITE_TURNSTILE_SITE_KEY

COPY package.json ./
RUN npm install --no-audit --no-fund \
    && chown -R node:node /app

COPY . .
RUN npm run build \
    && chown -R node:node /app

USER node
EXPOSE 3000

CMD ["npm", "run", "preview"]
