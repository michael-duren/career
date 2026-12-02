package napkin

// Sheet versions. A version names the numbers below and the generators that draw from them. Each
// round stores the version it was created with and is always rebuilt with that version's
// generators, so a change to a number, a latency midpoint or what a generator draws needs a new
// version, and the generators keep every older one.
const (
	// SheetV1 is the first sheet, ported from the prototype.
	SheetV1 = "2026"
	// SheetV2 keeps SheetV1's numbers; its leaderboard scenario draws inputs where memory can set
	// the cache node count.
	SheetV2 = "2026.2"
	// SheetVersion is the version new rounds are created with.
	SheetVersion = SheetV2
)

// KnownSheetVersion reports whether v is a sheet version the generators can rebuild.
func KnownSheetVersion(v string) bool { return v == SheetV1 || v == SheetV2 }

// Conventions.
const (
	SecondsPerDay = 86_400
	// DayShortcut is the 10⁵ seconds-per-day approximation; it runs about 15% high.
	DayShortcut = 1e5
	// PeakMin and PeakMax bound the usual peak-to-average ratio; events run 10× or more.
	PeakMin     = 2
	PeakMax     = 3
	PeakEvent   = 10
	BitsPerByte = 8
	// Log10Base62 is log₁₀ 62, used to size base62 codes.
	Log10Base62 = 1.79
	// AppCPUTarget is the CPU utilization an app server is planned at.
	AppCPUTarget = 0.7
)

// Latency midpoints in milliseconds: the values the latency questions add up (the POC's LAT).
const (
	LatSameAZ      = 0.5
	LatCrossAZ     = 1.5
	LatCrossRegion = 100
	LatCache       = 1
	LatDBMem       = 3
	LatDBDisk      = 15
	LatCommit      = 10
	LatKafka       = 3
)

// Hardware capabilities. Rates are per second, sizes in bytes, bandwidth in bits per second.
const (
	CacheOpsPerNode   = 100_000
	CacheOpsMax       = 200_000
	CacheMemoryBytes  = 1e12
	DBReadTPS         = 50_000
	DBWriteTPS        = 10_000
	DBWriteTPSMax     = 20_000
	DBStorageBytes    = 64 << 40
	AuroraBytes       = 256 << 40
	DBShardBytes      = 50 << 40
	DBConnectionsMin  = 5_000
	DBConnectionsMax  = 20_000
	AppConnections    = 100_000
	AppCoresMin       = 8
	AppCoresMax       = 64
	AppCPUScaleMin    = 0.7
	AppCPUScaleMax    = 0.8
	AppNICBitsPerSec  = 25e9
	AppMemoryMinBytes = 64e9
	AppMemoryMaxBytes = 512e9
	KafkaMsgsPerSec   = 1_000_000
	KafkaScaleMsgs    = 800_000
	KafkaStorageBytes = 50e12
	KafkaPartitions   = 200_000
)

// Sheet is the numbers sheet as the reference page shows it.
type Sheet struct {
	Version string
	Groups  []SheetGroup
}

// SheetGroup is one titled group of the sheet, such as "Latency".
type SheetGroup struct {
	Name string
	// Icon names the line icon shown next to the group heading.
	Icon string
	Rows []SheetRow
}

// SheetRow is one number to know. Scale, when set, says when to scale out.
type SheetRow struct {
	Label string
	Value string
	Scale string
}

// NumbersSheet returns the numbers sheet for SheetVersion; every version so far has the same
// numbers. Each call builds a new value, so callers may change what they get back.
func NumbersSheet() Sheet {
	return Sheet{
		Version: SheetVersion,
		Groups: []SheetGroup{
			{Name: "Conventions", Icon: "id", Rows: []SheetRow{
				{Label: "Seconds per day", Value: "86,400 ≈ 10⁵"},
				{Label: "Peak vs average", Value: "2–3× typical; events 10×+"},
				{Label: "Bytes → bits", Value: "× 8 (25 Gbps ≈ 3 GB/s)"},
				{Label: "log₁₀ 62", Value: "≈ 1.79 (62⁶ ≈ 57B, 62⁷ ≈ 3.5T)"},
				{Label: "2¹⁰ / 2³⁰ / 2⁴⁰", Value: "≈ 10³ / 10⁹ / 10¹²"},
				{Label: "App server req/s", Value: "cores ÷ CPU-sec per req × 0.7"},
			}},
			{Name: "Latency", Icon: "clock", Rows: []SheetRow{
				{Label: "Same AZ round trip", Value: "< 1 ms (use 0.5)"},
				{Label: "Cross-AZ, same region", Value: "1–2 ms"},
				{Label: "Cross-region", Value: "50–150 ms (use 100)"},
				{Label: "Cache read", Value: "< 1 ms (≈ 1 with network)"},
				{Label: "DB read, in memory", Value: "1–5 ms"},
				{Label: "DB read, from disk", Value: "5–30 ms"},
				{Label: "DB commit", Value: "5–15 ms"},
				{Label: "Kafka end to end", Value: "1–5 ms in region"},
			}},
			{Name: "Cache (Redis)", Icon: "cache", Rows: []SheetRow{
				{Label: "Throughput", Value: "100k–200k ops/s per node", Scale: "scale > 100k sustained"},
				{Label: "Memory", Value: "up to ~1 TB per node", Scale: "scale near 1 TB"},
				{Label: "Read latency", Value: "< 1 ms", Scale: "needs < 0.5 ms? scale"},
			}},
			{Name: "Database (Postgres / MySQL)", Icon: "database", Rows: []SheetRow{
				{Label: "Reads", Value: "up to 50k TPS"},
				{Label: "Writes", Value: "10k–20k TPS, simple writes", Scale: "scale > 10k sustained"},
				{Label: "Storage", Value: "64 TiB (Aurora 256)", Scale: "shard near 50 TiB"},
				{Label: "Connections", Value: "5k–20k"},
			}},
			{Name: "App server", Icon: "server", Rows: []SheetRow{
				{Label: "Connections", Value: "100k+ per instance", Scale: "scale near 100k"},
				{Label: "CPU", Value: "8–64 cores", Scale: "scale > 70–80%"},
				{Label: "Network", Value: "25 Gbps standard"},
				{Label: "Memory", Value: "64–512 GB"},
			}},
			{Name: "Kafka broker", Icon: "queue", Rows: []SheetRow{
				{Label: "Throughput", Value: "up to 1M msgs/s", Scale: "scale near 800k"},
				{Label: "Storage", Value: "up to 50 TB"},
				{Label: "Partitions", Value: "~200k per cluster"},
			}},
		},
	}
}
