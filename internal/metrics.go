package internal

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/felixge/httpsnoop"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	registry           *prometheus.Registry
	requests           *prometheus.CounterVec
	latency            *prometheus.HistogramVec
	active             prometheus.Gauge
	conversions        *prometheus.CounterVec
	conversionDuration *prometheus.HistogramVec
	converting         prometheus.Gauge
}

func NewMetrics() *Metrics {
	m := &Metrics{
		registry:           prometheus.NewRegistry(),
		requests:           prometheus.NewCounterVec(prometheus.CounterOpts{Name: "converter_http_requests_total", Help: "Completed HTTP requests."}, []string{"method", "route", "status"}),
		latency:            prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "converter_http_request_duration_seconds", Help: "HTTP request duration.", Buckets: []float64{.01, .05, .1, .5, 1, 5, 15, 60, 120, 300, 600}}, []string{"method", "route"}),
		active:             prometheus.NewGauge(prometheus.GaugeOpts{Name: "converter_http_requests_in_progress", Help: "Active HTTP requests."}),
		conversions:        prometheus.NewCounterVec(prometheus.CounterOpts{Name: "converter_conversions_total", Help: "Completed FFmpeg executions."}, []string{"format", "result"}),
		conversionDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "converter_conversion_duration_seconds", Help: "FFmpeg execution duration.", Buckets: []float64{.1, .5, 1, 5, 15, 30, 60, 120, 300, 600}}, []string{"format"}),
		converting:         prometheus.NewGauge(prometheus.GaugeOpts{Name: "converter_conversions_in_progress", Help: "Active FFmpeg executions."}),
	}
	m.registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}), m.requests, m.latency, m.active, m.conversions, m.conversionDuration, m.converting)
	for format := range allowedFormats {
		for _, result := range []string{"success", "error", "timeout", "canceled"} {
			m.conversions.WithLabelValues(format, result)
		}
	}
	return m
}

var AppMetrics = NewMetrics()

// Handler belongs on the private metrics listener only.
func (m *Metrics) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{}))
	return mux
}

func (m *Metrics) Instrument(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.Method
		switch method {
		case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "TRACE":
		default:
			method = "OTHER"
		}
		_, pattern := mux.Handler(r)
		route := "unmatched"
		switch pattern {
		case "GET /":
			if r.URL.Path == "/" {
				route = "/"
			}
		case "POST /convert":
			route = "/convert"
		case "GET /download/":
			route = "/download/"
		case "GET /formatinfo":
			route = "/formatinfo"
		case "GET /static/":
			route = "/static/"
		}
		m.active.Inc()
		defer m.active.Dec()
		result := httpsnoop.CaptureMetrics(mux, w, r)
		m.requests.WithLabelValues(method, route, strconv.Itoa(result.Code)).Inc()
		m.latency.WithLabelValues(method, route).Observe(result.Duration.Seconds())
	})
}

// observeConversion starts immediately before launching FFmpeg and finishes once.
func (m *Metrics) observeConversion(format string) func(context.Context, error) {
	start := time.Now()
	m.converting.Inc()
	return func(ctx context.Context, err error) {
		result := "success"
		if err != nil {
			switch ctx.Err() {
			case context.DeadlineExceeded:
				result = "timeout"
			case context.Canceled:
				result = "canceled"
			default:
				result = "error"
			}
		}
		elapsed := time.Since(start).Seconds()
		m.converting.Dec()
		m.conversions.WithLabelValues(format, result).Inc()
		m.conversionDuration.WithLabelValues(format).Observe(elapsed)
		log.Printf("conversão format=%s result=%s duration_seconds=%.3f", format, result, elapsed)
	}
}
