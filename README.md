# API concurrente de verificaciones con Go

API REST de demostración para registrar y consultar resultados con su hash de evidencia. El repositorio contiene datos sintéticos. La aplicación y la persistencia se ejecutaron con PostgreSQL 16 local. El perfil de Neon queda documentado para validación con una cuenta habilitada.

- [Informe técnico final en PDF](docs/Informe_API_Go.pdf)
- [Recibo de integración local](evidencias/integracion.json)
- [Pruebas y tiempos de comparación](evidencias/controles-go.txt)

## Ejecutar la demostración

```sh
docker compose -p api-go-centaurus up -d --build
curl http://127.0.0.1:18956/health
python scripts/verify_demo.py --output evidencias/integracion.json --restart
docker compose -p api-go-centaurus stop
```

La API solo se publica en el host local y PostgreSQL queda dentro de la red del proyecto Compose. Las credenciales de Compose son ficticias y de uso exclusivo en el laboratorio. El volumen de PostgreSQL conserva registros tras reiniciar. La prueba escribe registros de ejemplo separados por un prefijo de corrida. Para un entorno ya provisionado, aplicar la migración SQL de forma explícita antes de arrancar la API.

## Rutas

| Método y ruta | Resultado |
| --- | --- |
| GET /health | 200 si hay un proceso iniciado |
| POST /verifications | 201 y Location, 409 si el ID existe |
| GET /verifications/{id} | 200 con el registro, 404 si falta, 504 con timeout |
| PUT /verifications/{id} | 200 actualizado, 400 si difieren los ID, 404 si falta |
| DELETE /verifications/{id} | 204, 404 si falta |
| POST /batch | 200 y lista de resultados en el orden pedido |

El alta requiere `id`, `source`, `status` (confirmed o failed) y `sha256` en minúsculas. El identificador de la ruta es la clave del reemplazo. `/batch` acepta entre uno y 32 ID, incluidos repetidos. Cada resultado indica found, missing, timeout o unavailable. La validación devuelve 400 y evita cuerpos JSON arbitrariamente grandes. Los errores de persistencia se registran sin datos del cuerpo, secretos ni nombres de archivos de entrada.

```text
Cliente → net/http → middleware de registro y recuperación
    → Handler REST → repositorio → pgxpool → PostgreSQL
    → Handler batch → canal de índices → hasta 4 workers
        → repositorio → pgxpool → resultados en el orden de entrada
```

El servidor pasa el contexto HTTP a la base. Cada consulta tiene 250 ms en Compose, y el lote completo tiene un límite de 5 s. `pgxpool` permite hasta ocho conexiones por proceso. El canal de índices carga de antemano el lote validado de hasta 32 filas. Cada worker escribe una posición exclusiva y `WaitGroup` asegura que todos terminaron antes de serializar la respuesta. Ante SIGTERM o interrupción, la API drena las solicitudes y cierra el pool. El middleware normaliza fallas antes de enviar una respuesta y registra método, código y duración.

## Configuración y Neon

`.env.example` muestra la forma del DSN. `internal/config` carga variables con godotenv, valida límites y exige DATABASE_URL antes de escuchar. Para Neon, aplicar [la migración](migrations/001_verifications.sql) al proyecto y cargar el DSN pooled con `sslmode=verify-full` por una variable segura. En ese entorno se puede ejecutar solo el servicio `api` con `--no-deps` tras exportar DATABASE_URL. La conexión a Neon y el despliegue público de la API no se ejecutaron. Los controles de autenticación y exposición necesarios para operar fuera de loopback quedan fuera de esta demostración.

## Verificación

```sh
go test -race ./...
go vet ./...
go test -bench BenchmarkBatch -benchtime=3x ./internal/handler
```

Las pruebas comprueban que un elemento lento no borra los resultados de los demás y que una consulta cancelada no deja trabajo activo. La integración con PostgreSQL real probó 12 altas concurrentes, validación, GET/PUT/DELETE, duplicado, resultado parcial y persistencia después del reinicio. La comparación de latencia aisló la concurrencia con esperas simuladas y tres repeticiones por variante. Es una prueba exploratoria de esa carga, no una estimación para producción.

[Documentación de net/http](https://pkg.go.dev/net/http) · [pgxpool](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool) · [Patrones de Go para cancelación](https://go.dev/blog/pipelines)
