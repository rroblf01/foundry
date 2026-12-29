---
description: Versionado semántico, cadencia de releases, soporte a largo plazo y construcción de la documentación de Foundry.
---

# Versionado, releases y soporte

Foundry sigue [Versionado Semántico](https://semver.org/) en la ruta de módulo
`github.com/rroblf01/foundry/v3`.

## Contrato de compatibilidad

- Las versiones **mayor** pueden cambiar la API exportada o las rutas de módulo. Cada versión mayor incluye una guía de migración en `docs/` (por ejemplo `migration_2.x_to_3.0.md`).
- Las versiones **menor** añaden funcionalidad compatible hacia atrás y pueden añadir nuevos campos opcionales a structs de configuración/opciones.
- Las versiones **parche** contienen correcciones de errores y seguridad sin cambios de API.
- Los identificadores obsoletos llevan un comentario `Deprecated:` que indica el reemplazo y la primera versión mayor en la que podrán eliminarse. Se mantienen al menos durante el resto de la línea mayor actual.
- Herramienta Go: la versión declarada en `go.mod` es el mínimo soportado. Las versiones más recientes de Go se prueban en CI cuando están disponibles.
- Bases de datos: SQLite, PostgreSQL (con PostGIS/pgvector/pg_trgm opcionales) y MySQL/MariaDB forman la matriz probada. Las funciones específicas de un motor se documentan como tales.

## Cadencia de releases

- Las versiones menores se publican cuando un conjunto coherente de funciones está completo y CI está en verde (aproximadamente cada pocas semanas; no hay un calendario fijo).
- Las versiones de parche y seguridad se publican según sea necesario. Los informes de seguridad siguen [SECURITY.md](https://github.com/rroblf01/foundry/blob/main/SECURITY.md).
- Cada release actualiza `CHANGELOG.md`, el estado de `README.md`, la documentación y la puerta de release en `docs/release_checklist.md`.
- Puertas de CI: `gofmt`, `go vet`, tests con race detector, cobertura mínima, suites de integración PostgreSQL/MySQL/PostGIS, fuzzing, comprobaciones de accesibilidad, ejemplos y pruebas de humo de benchmarks.
- Los puntos de extensión de terceros se documentan en `docs/ecosystem.md`; el módulo principal mantiene cero dependencias externas, mientras que las integraciones opcionales pueden vivir en módulos separados que importen Foundry.

## Soporte a largo plazo

Actualmente hay una única línea de desarrollo activa (`v3.x`) y ninguna rama LTS con personal propio. Cuando exista una línea estable `v4`, la versión mayor anterior recibirá correcciones de seguridad y errores críticos durante al menos seis meses después del primer lanzamiento menor de `v4`. Los proyectos que necesiten soporte más largo deben fijar versiones exactas y seguir el changelog.

## Documentación

El sitio de documentación en español se genera en la raíz desde `docs-es/` hacia `site/` con `mkdocs build --strict`. La documentación en inglés se genera directamente desde `docs/` hacia `site/en/` con `mkdocs build --strict -f mkdocs.en.yml -d site/en`. Ambos sitios se reconstruyen en CI y los tests del repositorio los validan; no hay directorios de documentación por versión.

El selector de idioma de la cabecera enlaza cada página con su equivalente en el otro idioma. Las páginas de referencia exclusivas en inglés enlazan con la página en español más cercana.

## Actualizar

1. Lee la guía de migración de la versión mayor de destino y las entradas de `CHANGELOG.md` de cada release intermedio.
2. Ejecuta `go run . check --deploy` y `go test ./...` en el proyecto.
3. Regenera migraciones solo cuando el changelog indique que cambió la salida del esquema, y revisa el diff antes de aplicarlo.
