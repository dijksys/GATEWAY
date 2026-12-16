FROM node:22-bookworm-slim

WORKDIR /app

COPY package.json ./
RUN npm install --no-audit --no-fund \
    && chown -R node:node /app

COPY . .
RUN npm run build \
    && chown -R node:node /app

USER node
EXPOSE 3000

CMD ["npm", "run", "preview"]
