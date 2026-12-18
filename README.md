# GATEWAY

GATEWAY es una plantilla base de autenticación **passwordless** mediante códigos OTP de seis dígitos enviados por correo electrónico. Incluye registro y login con verificación de correo, sesiones con cookie `HttpOnly`, opción «Recordarme en este dispositivo», protección con Cloudflare Turnstile y envío de correo con Resend. El frontend es una SPA en React y el backend es una API REST en Go; ambos se ejecutan con PostgreSQL dentro de Docker Compose.

## 1. Arquitectura y servicios

```text
Navegador
   │  http://localhost:3000
   ▼
frontend (React + Vite + TypeScript + Tailwind + Lucide)
   │  /api/v1  → proxy de Vite
   ▼
backend (API Go, /api/v1)
   ├──► db (PostgreSQL 17)
   ├──► Resend (https://api.resend.com/emails)
   └──► Cloudflare Turnstile (https://challenges.cloudflare.com/turnstile/v0/siteverify)
```

- **frontend**: React 19, Vite 6, TypeScript, Tailwind CSS 4 y Lucide. Se construye con Node 22 y se sirve con `vite preview` en el puerto `3000` del contenedor. El navegador consume la API mediante rutas relativas `/api/v1`; Vite las reenvía al servicio interno `backend:8080` (con `xfwd` para propagar la IP real). No se publica HTML desde el backend.
- **backend**: API REST en Go 1.25 (`net/http`), con `pgx/v5` para PostgreSQL. Expone `/api/v1`, ejecuta las migraciones SQL embebidas al arrancar y usa el módulo `auth` y `users`. El contenedor escucha en `8080`, pero el puerto del host queda enlazado solo a `127.0.0.1:8080` por defecto.
- **db**: PostgreSQL 17 Alpine con el volumen persistente `postgres_data`. No publica ningún puerto al host en el Compose actual; solo es accesible desde la red interna `auth_net`.
- **Resend**: proveedor de correo. Con `RESEND_API_KEY=dev_mock` (o vacía) se usa un emisor simulado que escribe el OTP en los logs del backend; con una clave real se envía el correo HTML (con alternativa en texto plano) por la API de Resend.
- **Cloudflare Turnstile**: protege las solicitudes de OTP y la verificación del código. El frontend obtiene el token con el widget y el backend lo valida contra `siteverify`, comprobando también la acción (`login`/`register` y `login_verify`/`register_verify`).

Endpoints principales bajo `/api/v1`:

| Método | Ruta | Descripción |
| --- | --- | --- |
| GET | `/api/v1/health` | Estado del servicio y de la conexión a PostgreSQL |
| POST | `/api/v1/auth/register/request-otp` | Solicita OTP para registro (`full_name`, `email`, `turnstile_token`) |
| POST | `/api/v1/auth/register/verify-otp` | Verifica OTP, crea el usuario y la sesión |
| POST | `/api/v1/auth/login/request-otp` | Solicita OTP para inicio de sesión (`email`, `turnstile_token`) |
| POST | `/api/v1/auth/login/verify-otp` | Verifica OTP y crea la sesión |
| GET | `/api/v1/auth/me` | Devuelve el usuario autenticado (requiere cookie `auth_session`) |
| POST | `/api/v1/auth/logout` | Revoca la sesión en la base de datos y borra la cookie |

Las rutas del frontend son `/login`, `/register` y `/continue` (ruta protegida tras autenticarse).

## 2. Requisitos previos

### Ruta recomendada: Docker Compose

No necesitas instalar Go, Node.js ni PostgreSQL en tu máquina.

- **Git** para clonar el repositorio (o descargar el ZIP y descomprimirlo).
- **Docker Desktop** actualizado en Windows o macOS, o **Docker Engine** en Linux, con el daemon iniciado.
- **Docker Compose v2** (comando `docker compose`, con espacio).
- **make** es opcional: el `Makefile` facilita los comandos, pero puedes usar `docker compose` directamente.

### Ruta alternativa sin contenedores (solo desarrollo)

- **Go 1.25.0** (versión declarada en `backend/go.mod`).
- **Node.js 22** y **npm** (el `frontend/Dockerfile` usa Node 22).
- **PostgreSQL 17** accesible desde tu máquina.

## 3. Instalación inicial recomendada con Docker Compose

Desde la raíz del repositorio:

```bash
# Crear el archivo local de variables de entorno.
cp .env.example .env

# Construir las imágenes y levantar PostgreSQL, backend y frontend.
docker compose up -d --build

# Revisar el estado de los servicios.
docker compose ps

# Consultar los logs si algún servicio no inicia.
docker compose logs -f
```

Alternativa con `make` (si lo tienes instalado):

```bash
make up
```

`make up` copia `.env.example` a `.env` cuando `.env` no existe y después ejecuta `docker compose up -d --build`. Si no tienes `make`, usa los comandos Docker anteriores.

El arranque es secuencial gracias a los healthchecks: primero `db` (healthy), después `backend` (healthy) y por último `frontend`.

## 4. Configuración de variables de entorno

Copia `.env.example` a `.env` y ajusta los valores. El archivo `.env` está ignorado por Git; no lo subas al repositorio. Docker Compose lee `.env` automáticamente para interpolar las variables del `docker-compose.yml`.

### PostgreSQL

| Variable | Valor de ejemplo | Propósito |
| --- | --- | --- |
| `POSTGRES_USER` | `gateway` | Usuario de PostgreSQL (creado al inicializar el volumen) |
| `POSTGRES_PASSWORD` | `gateway` | Contraseña de PostgreSQL; valor solo para desarrollo |
| `POSTGRES_DB` | `gateway` | Nombre de la base de datos |

Con estas tres variables, Compose construye internamente `DATABASE_URL` para el backend: `postgres://USUARIO:CONTRASEÑA@db:5432/BASE?sslmode=disable`. No hace falta definir `DATABASE_URL` en `.env` para Docker.

### Backend

| Variable | Valor de ejemplo | Propósito |
| --- | --- | --- |
| `BACKEND_PORT` | `8080` | Puerto del host donde se publica la API; se enlaza a `127.0.0.1`. Dentro del contenedor el backend siempre escucha en `8080` |
| `APP_ENV` | `development` | Entorno de la aplicación (`production` activa avisos de configuración insegura) |
| `FRONTEND_ORIGIN` | `http://localhost:3000` | Origen permitido por CORS en el backend |
| `COOKIE_SECURE` | `false` | Si es `true`, la cookie `auth_session` solo se envía por HTTPS (`Secure`). En local por HTTP debe ser `false` |
| `RESEND_API_KEY` | `dev_mock` | Clave de API de Resend. Con `dev_mock` o vacía se usa el emisor simulado (modo desarrollo) |
| `RESEND_FROM_EMAIL` | `"GATEWAY <onboarding@resend.dev>"` | Remitente del correo. El valor de ejemplo es solo para desarrollo |
| `OTP_SECRET` | `change-me-with-openssl-rand-hex-32` | Secreto (pepper) para el HMAC-SHA256 de los OTP. El valor de ejemplo es un placeholder; cámbialo por uno aleatorio |
| `TURNSTILE_SECRET_KEY` | `1x0000000000000000000000000000000AA` | Secret key de Cloudflare Turnstile. El valor de ejemplo es la clave oficial de prueba (solo desarrollo) |
| `TURNSTILE_ENABLED` | `true` | Activa la validación Turnstile. `false` solo omite la validación en entornos distintos de `production` (en producción se ignora y se mantiene activa) |

### Frontend

| Variable | Valor de ejemplo | Propósito |
| --- | --- | --- |
| `FRONTEND_PORT` | `3000` | Puerto del host donde se publica el frontend |
| `ALLOWED_HOSTS` | `a-415.win,.a-415.win,localhost,127.0.0.1` | Lista separada por comas de hosts que Vite acepta en `server`/`preview`. Debe incluir los hosts con los que accedes al frontend (por ejemplo `localhost` o tu dominio) |
| `VITE_TURNSTILE_SITE_KEY` | `1x00000000000000000000AA` | Site key pública de Turnstile. Vite la incrusta en el bundle al construir la imagen frontend; si la cambias, reconstruye el frontend (`docker compose up -d --build frontend`). El valor de ejemplo es la site key oficial de prueba (solo desarrollo) |

Notas importantes:

- **`RESEND_API_KEY=dev_mock` o vacía** activa el emisor simulado: no se envía ningún correo real y el OTP se escribe en los logs del backend. Para verlo:
  ```bash
  docker compose logs -f backend
  ```
- **`OTP_SECRET`** es un secreto usado para el HMAC de los OTP. El valor de `.env.example` es un placeholder; genera uno aleatorio con `openssl rand -hex 32`.
- **`VITE_TURNSTILE_SITE_KEY`** se incrusta en el bundle durante la construcción de la imagen frontend. Al cambiarlo, reconstruye el frontend con `docker compose up -d --build frontend`.
- **`ALLOWED_HOSTS`** debe incluir los hosts usados para acceder al frontend; si no, Vite responde con error de host no permitido.
- Los valores de ejemplo de PostgreSQL, Resend, Turnstile y `OTP_SECRET` son de desarrollo. No los uses en producción.

## 5. Ejecución y acceso local

Con el stack levantado:

- **Frontend:** http://localhost:3000 (redirige a `/login` o `/continue` según la sesión).
- **Health check de la API (directo):** http://localhost:8080/api/v1/health (el backend escucha en `127.0.0.1:8080` del host).
- **Health check a través del proxy del frontend:** http://localhost:3000/api/v1/health.
- **Base de datos:** PostgreSQL no publica puerto al host en el Compose actual. No podrás conectarte con una herramienta local a `localhost:5432` sin publicar antes el puerto en `docker-compose.yml`. Para usar `psql` dentro del contenedor:
  ```bash
  docker compose exec db psql -U gateway -d gateway
  ```
  (ajusta usuario y base si cambiaste `POSTGRES_USER`/`POSTGRES_DB`).

El frontend llama a `/api/v1` en el mismo origen (`http://localhost:3000`) y Vite redirige esas peticiones a `http://backend:8080` dentro de la red `auth_net`. Por eso las cookies de sesión funcionan sin configurar CORS entre puertos.

## 6. Cómo obtener el OTP en desarrollo local

Con `RESEND_API_KEY=dev_mock` (valor por defecto de `.env.example`) o vacía, el backend usa el emisor simulado `devSender`: no llama a Resend y escribe el código OTP en sus logs.

```bash
docker compose logs -f backend
```

Busca una línea similar a:

```text
msg="DEV EMAIL (Resend mock): OTP code" to=tu@correo.com purpose=login code=123456 expires_in=10m0s
```

Copia el valor de `code` e introdúcelo en la pantalla «Revisa tu correo». El campo `purpose` indica si el código es para `login` o `register`. El código expira a los 10 minutos y es de un solo uso.

Si configuras una `RESEND_API_KEY` real, el emisor simulado deja de usarse, el OTP ya no se imprime en los logs y el correo se envía por Resend.

## 7. Configuración del envío real con Resend

1. Crea o configura una cuenta en [Resend](https://resend.com) y genera una API key.
2. Verifica el dominio remitente en Resend y completa los registros DNS (SPF/DKIM) que indique el proveedor.
3. En `.env`, asigna tu clave real a `RESEND_API_KEY`.
4. Configura `RESEND_FROM_EMAIL` con una dirección de un dominio verificado, por ejemplo `GATEWAY <no-reply@tudominio.com>`.
5. Reconstruye y reinicia el backend:
   ```bash
   docker compose up -d --build backend
   ```
6. Revisa los logs (`docker compose logs -f backend`) y prueba un envío real solicitando un OTP.

`onboarding@resend.dev` es el remitente de ejemplo del entorno de desarrollo; no debe usarse como remitente definitivo de producción. El correo enviado incluye versión HTML y alternativa en texto plano (`text`) en el payload de Resend.

## 8. Configuración de Turnstile

`.env.example` incluye las claves oficiales de prueba de Cloudflare Turnstile para desarrollo local:

- Site key de prueba: `1x00000000000000000000AA` (`VITE_TURNSTILE_SITE_KEY`)
- Secret key de prueba: `1x0000000000000000000000000000000AA` (`TURNSTILE_SECRET_KEY`)

Para producción (o para probar el flujo real con widget propio):

1. Crea un widget en el panel de Cloudflare Turnstile con el dominio donde se usará la aplicación.
2. Copia la **site key** pública en `VITE_TURNSTILE_SITE_KEY`.
3. Copia la **secret key** en `TURNSTILE_SECRET_KEY` (solo backend; nunca en el frontend ni en el repositorio).
4. Reconstruye el frontend para incrustar la nueva site key pública en el bundle:
   ```bash
   docker compose up -d --build frontend
   ```
5. Reconstruye el backend si cambiaste la secret key:
   ```bash
   docker compose up -d --build backend
   ```

El backend valida `success` y la acción (`action`) devuelta por Cloudflare: `login`/`register` al solicitar el OTP y `login_verify`/`register_verify` al verificar el código (el reenvío de OTP usa el widget del Paso 2 con su acción `*_verify`).

Nota sobre desarrollo local: con las claves oficiales de prueba, `siteverify` responde `success: true` pero no devuelve el campo `action`, por lo que la validación estricta de acción del backend rechazará el token. Para probar el flujo completo en local usa las claves reales de tu widget o, solo en desarrollo (`APP_ENV` distinto de `production`), pon `TURNSTILE_ENABLED=false` para omitir la verificación. En producción `TURNSTILE_ENABLED=false` se ignora.

## 9. Comandos habituales

| Comando | Equivalente Docker | Descripción |
| --- | --- | --- |
| `make up` | `cp .env.example .env` (si falta) y `docker compose up -d --build` | Crea `.env` si no existe, construye imágenes y levanta los servicios |
| `make down` | `docker compose down` | Detiene y elimina los contenedores y la red; conserva el volumen de PostgreSQL |
| `make logs` | `docker compose logs -f` | Muestra los logs en tiempo real |
| `make reset` | `docker compose down -v && docker compose up -d --build` | **Elimina el volumen `postgres_data`** y vuelve a levantar todo desde cero |

Otros comandos útiles:

```bash
docker compose ps                    # estado de los servicios
docker compose up -d --build frontend  # reconstruir solo el frontend (p. ej. tras cambiar VITE_TURNSTILE_SITE_KEY)
docker compose up -d --build backend   # reconstruir solo el backend (p. ej. tras cambiar RESEND_API_KEY)
docker compose config                # validar la configuración de Compose
```

> **Advertencia:** `make reset` ejecuta `docker compose down -v`, que borra el volumen persistente de PostgreSQL y, con él, todos los usuarios, sesiones y códigos OTP guardados. No lo uses como primer paso para resolver un error.

## 10. Desarrollo local sin contenedores (alternativa)

La ruta principal es Docker Compose. Esta sección es solo una alternativa para desarrollar el backend o el frontend por separado.

### Backend con Go

Requisitos: Go 1.25.0 y una instancia de PostgreSQL 17 accesible. El backend no lee `.env` por sí solo: las variables deben estar exportadas en tu entorno (o usar tu propio gestor de entorno).

```bash
cd backend
go mod download
go test ./...
# Exporta antes las variables necesarias, por ejemplo:
# export DATABASE_URL="postgres://gateway:gateway@localhost:5432/gateway?sslmode=disable"
# export PORT=8080
# export RESEND_API_KEY=dev_mock
# export OTP_SECRET="$(openssl rand -hex 32)"
# export TURNSTILE_ENABLED=false   # solo en desarrollo, si no usas un widget real
go run ./cmd/api
```

`DATABASE_URL` es obligatoria para que el backend conecte con PostgreSQL. El Compose actual no publica el puerto `5432` de la base de datos al host: para ejecutar `go run ./cmd/api` necesitas una PostgreSQL 17 local (o publicar el puerto / crear una configuración de desarrollo adicional). El backend aplica las migraciones automáticamente al arrancar.

### Frontend con Node.js

Requisitos: Node.js 22 y npm. Scripts disponibles en `frontend/package.json`: `dev`, `build` y `preview` (no hay script de tests).

```bash
cd frontend
npm install
# Para apuntar el proxy al backend nativo (por defecto apunta a http://backend:8080, que solo existe en Docker):
BACKEND_PROXY_TARGET=http://localhost:8080 npm run dev
```

- `BACKEND_PROXY_TARGET` permite cambiar el destino del proxy `/api/v1` en desarrollo nativo; por defecto es `http://backend:8080`.
- `ALLOWED_HOSTS` acepta una lista separada por comas de hosts permitidos por Vite; por defecto `a-415.win,.a-415.win,localhost,127.0.0.1`.
- Para el widget real, exporta `VITE_TURNSTILE_SITE_KEY` en el entorno antes de `npm run dev` o crea un archivo de entorno de Vite en `frontend/` (no versionado).
- El frontend consume `/api/v1`; en desarrollo nativo el proxy de Vite reenvía al backend indicado por `BACKEND_PROXY_TARGET`.

## 11. Pruebas y solución de problemas

### Pruebas

Backend:

```bash
cd backend
go test ./...
```

También puedes ejecutar los tests dentro de un contenedor Go sin instalar Go en el host:

```bash
docker run --rm -v "$PWD/backend":/src -w /src golang:1.25-alpine go test ./...
```

La imagen del servicio `backend` es Alpine con el binario compilado y no incluye el toolchain de Go, por lo que `docker compose exec backend go test ./...` no está disponible.

Frontend (no hay script de tests unitarios; se valida con TypeScript y el build de producción):

```bash
cd frontend
npm install
npm run build
```

Validación de la configuración de Docker Compose:

```bash
docker compose config
```

### Problemas frecuentes

| Problema | Causa probable | Solución |
| --- | --- | --- |
| `Cannot connect to the Docker daemon` | Docker no está iniciado | Inicia Docker Desktop o el servicio `docker` y reintenta |
| El puerto `3000` u `8080` está ocupado | Otro proceso usa ese puerto | Cambia `FRONTEND_PORT` o `BACKEND_PORT` en `.env` y ejecuta `docker compose up -d` (el backend dentro del contenedor sigue en `8080`; el health check directo pasa a `http://localhost:BACKEND_PORT/api/v1/health`) |
| El backend no conecta con PostgreSQL | `db` no está sana o las credenciales cambiaron después de crear el volumen | Revisa `docker compose ps` y `docker compose logs backend`. Si cambiaste `POSTGRES_*` tras la primera inicialización, el volumen conserva las credenciales antiguas: aplica el cambio en la base (`ALTER USER`) o recrea el volumen con `docker compose down -v` (borra los datos) |
| No llega el correo o no aparece el OTP | `RESEND_API_KEY` sigue en `dev_mock` (no envía correo real) o falta configuración de Resend | Con `dev_mock`, lee el OTP en `docker compose logs -f backend`. Para envío real configura `RESEND_API_KEY`, dominio verificado y `RESEND_FROM_EMAIL` |
| Turnstile rechaza siempre el token | Se mezclaron claves de prueba y producción, el hostname no coincide con el widget, o con claves de prueba `siteverify` no devuelve `action` | Usa site key y secret key del mismo widget/entorno, añade el dominio al widget y a `ALLOWED_HOSTS`; en desarrollo local usa claves reales o `TURNSTILE_ENABLED=false` |
| Cambiaste `VITE_TURNSTILE_SITE_KEY` y el widget sigue con la clave antigua | La site key se incrusta al construir la imagen frontend | Reconstruye el frontend: `docker compose up -d --build frontend` |
| `No se pudo cargar la verificación de seguridad` o host bloqueado | El host usado no está en `ALLOWED_HOSTS` o no hay salida a `challenges.cloudflare.com` | Añade el host a `ALLOWED_HOSTS` en `.env` y reinicia el frontend; revisa la conexión del contenedor |
| La cookie de sesión no se guarda en local | `COOKIE_SECURE=true` con acceso por HTTP | Usa `COOKIE_SECURE=false` en desarrollo local por HTTP; en producción sirve la app por HTTPS con `COOKIE_SECURE=true` |
| No puedo conectarme a `localhost:5432` | El servicio `db` no publica puertos al host | Usa `docker compose exec db psql -U gateway -d gateway` o publica el puerto en `docker-compose.yml` para desarrollo |
| `make: command not found` | `make` no está instalado | Ejecuta los comandos `docker compose` equivalentes de la tabla de comandos habituales |
| Los tests del backend fallan al ejecutarlos con `docker compose exec backend go test` | La imagen runtime no incluye Go | Ejecuta `go test ./...` con Go 1.25 nativo o con el contenedor `golang:1.25-alpine` mostrado arriba |

## 12. Seguridad de producción

Antes de exponer GATEWAY en producción:

- **No uses las credenciales predeterminadas de PostgreSQL** (`gateway`/`gateway`). Define una contraseña robusta y ten en cuenta que solo se aplica al inicializar un volumen nuevo.
- **Genera un `OTP_SECRET` aleatorio**, por ejemplo con `openssl rand -hex 32`, y no reutilices el placeholder de `.env.example`.
- Configura **`APP_ENV=production`**, **`COOKIE_SECURE=true`** y **`FRONTEND_ORIGIN`** con el origen HTTPS real (por ejemplo `https://tu-dominio.com`).
- Usa **claves reales de Turnstile y Resend**; no uses las claves de prueba ni `TURNSTILE_ENABLED=false` en producción.
- Configura **`RESEND_FROM_EMAIL`** con una dirección de un dominio verificado en Resend; `onboarding@resend.dev` es solo para desarrollo.
- No uses **`RESEND_API_KEY=dev_mock`** en producción: escribe los OTP en los logs del backend.
- **No versiones `.env` ni publiques claves privadas** (`RESEND_API_KEY`, `TURNSTILE_SECRET_KEY`, `OTP_SECRET`, contraseñas). El repositorio incluye `.gitignore` para `.env`, pero verifica siempre `git status` antes de hacer commit.
- Publica el frontend detrás de un **proxy inverso con HTTPS** (Caddy, Nginx, Traefik o similar): el contenedor `frontend` sirve HTTP en el puerto `3000` y la cookie `Secure` requiere HTTPS. Añade tu dominio a `ALLOWED_HOSTS`.
- El puerto del backend está enlazado a `127.0.0.1` por defecto; no lo expongas públicamente sin TLS y las protecciones adecuadas.
- Ajusta el límite de intentos, el cooldown y la expiración del OTP según tus requisitos de seguridad si modificas la configuración del backend.
