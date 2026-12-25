"""Check direct imports of migrated business packages, without transitive bans."""
import json
import subprocess

root = "github.com/QuantumNous/new-api/"
blocked = ("model", "controller", "middleware", "router", "relay", "service",
           "common", "setting", "internal/bootstrap")
external = ("github.com/gin-gonic/gin", "gorm.io/", "github.com/go-redis/")
data = subprocess.check_output(["go", "list", "-json", "./..."], text=True, encoding="utf-8")
decoder = json.JSONDecoder()
offset = 0
errors = []
while offset < len(data):
    if data[offset].isspace():
        offset += 1
        continue
    package, offset = decoder.raw_decode(data, offset)
    name = package["ImportPath"].removeprefix(root)
    if not name.startswith("internal/") or name == "internal/bootstrap":
        continue
    for dependency in package.get("Imports", []):
        local = dependency.removeprefix(root)
        if dependency.startswith(external) or any(
            local == prefix or local.startswith(prefix + "/") for prefix in blocked
        ):
            errors.append(f"{name} imports {dependency}")
if errors:
    raise SystemExit("\n".join(errors))
