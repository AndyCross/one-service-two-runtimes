// The orders service, .NET edition. Minimal API, no packages beyond the shared
// framework. The same file builds with the JIT (dotnet publish) and with Native
// AOT (dotnet publish -p:PublishAot=true); the JSON source generator makes the
// second one possible.
//
//   GET  /healthz          -> 200 "ok"
//   POST /orders           -> 201 {order}   or 400 {"error": ...}
//   GET  /orders/{id}      -> 200 {order}   or 404 {"error": "not found"}
//
// The store is an in-memory dictionary capped at 10,000 orders, oldest evicted.
using System.Security.Cryptography;
using System.Text.Json.Serialization;

var builder = WebApplication.CreateSlimBuilder(args);
builder.Services.ConfigureHttpJsonOptions(o =>
    o.SerializerOptions.TypeInfoResolverChain.Insert(0, AppJsonContext.Default));
builder.Logging.ClearProviders();

var app = builder.Build();
var store = new Store();

app.MapGet("/healthz", () => Results.Text("ok"));

app.MapPost("/orders", (NewOrder n) =>
{
    if (Validate(n) is { } err)
        return Results.Json(new Error(err), AppJsonContext.Default.Error, statusCode: 400);
    var total = 0;
    foreach (var l in n.Lines!) total += l.Qty * l.UnitPence;
    var o = new Order(NewId(), n.Customer!, n.Lines, total, DateTime.UtcNow);
    store.Put(o);
    return Results.Json(o, AppJsonContext.Default.Order, statusCode: 201);
});

app.MapGet("/orders/{id}", (string id) =>
    store.TryGet(id, out var o)
        ? Results.Json(o, AppJsonContext.Default.Order)
        : Results.Json(new Error("not found"), AppJsonContext.Default.Error, statusCode: 404));

app.Run();

static string? Validate(NewOrder n)
{
    if (string.IsNullOrEmpty(n.Customer)) return "customer is required";
    if (n.Lines is null || n.Lines.Count == 0 || n.Lines.Count > 100) return "between 1 and 100 lines";
    foreach (var l in n.Lines)
        if (string.IsNullOrEmpty(l.Sku) || l.Qty <= 0 || l.UnitPence < 0)
            return "each line needs a sku, a positive qty and a non-negative unit_pence";
    return null;
}

static string NewId() => Convert.ToHexStringLower(RandomNumberGenerator.GetBytes(8));

record Line([property: JsonPropertyName("sku")] string? Sku,
            [property: JsonPropertyName("qty")] int Qty,
            [property: JsonPropertyName("unit_pence")] int UnitPence);

record NewOrder([property: JsonPropertyName("customer")] string? Customer,
                [property: JsonPropertyName("lines")] List<Line>? Lines);

record Order([property: JsonPropertyName("id")] string Id,
             [property: JsonPropertyName("customer")] string Customer,
             [property: JsonPropertyName("lines")] List<Line> Lines,
             [property: JsonPropertyName("total_pence")] int TotalPence,
             [property: JsonPropertyName("created_at")] DateTime CreatedAt);

record Error([property: JsonPropertyName("error")] string Message);

[JsonSerializable(typeof(NewOrder))]
[JsonSerializable(typeof(Order))]
[JsonSerializable(typeof(Error))]
partial class AppJsonContext : JsonSerializerContext { }

class Store
{
    const int Max = 10_000;
    readonly Lock _lock = new();
    readonly Dictionary<string, Order> _orders = new(Max);
    readonly string?[] _ring = new string?[Max];
    int _next;

    public void Put(Order o)
    {
        lock (_lock)
        {
            if (_ring[_next] is { } old) _orders.Remove(old);
            _ring[_next] = o.Id;
            _next = (_next + 1) % Max;
            _orders[o.Id] = o;
        }
    }

    public bool TryGet(string id, out Order? o)
    {
        lock (_lock) return _orders.TryGetValue(id, out o);
    }
}
