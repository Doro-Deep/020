package service

import (
	"context"
	"distributed-file-storage/internal/config"
	"io"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	// 默认读取/写入缓冲区大小
	defaultBufferSize = 64 * 1024 // 64KB

	// 最小等待时间，避免频繁的短 sleep
	minWaitTime = 1 * time.Millisecond

	// 最大等待时间，避免无限等待
	maxWaitTime = 1 * time.Second
)

// RateLimitService 限速服务
// 负责上传和下载的流量控制
// 使用令牌桶算法 (golang.org/x/time/rate)
type RateLimitService struct {
	config *config.RateLimitConfig

	// 读写锁保护配置更新
	mu sync.RWMutex
}

// NewRateLimitService 创建限速服务实例
func NewRateLimitService(cfg *config.RateLimitConfig) *RateLimitService {
	return &RateLimitService{
		config: cfg,
	}
}

// RateLimiter 独立的限流器实例
// 每个传输创建一个独立实例，避免配置更新影响正在进行的传输
type RateLimiter struct {
	// 令牌桶限流器
	limiter *rate.Limiter

	// 限速配置（创建时的快照）
	rateLimit  int64 // 字节/秒
	burstLimit int64 // 突发大小（字节）

	// 是否启用限速
	enabled bool
}

// NewRateLimiter 创建独立的限流器实例
// rateLimit: 速度限制（字节/秒），<=0 表示不限速
// burstLimit: 突发大小（字节），<=0 使用默认值
func NewRateLimiter(rateLimit int64, burstLimit int64) *RateLimiter {
	if rateLimit <= 0 {
		return &RateLimiter{
			enabled: false,
		}
	}

	// 设置合理的突发大小
	if burstLimit <= 0 {
		// 默认突发大小为 1 秒的流量或 1MB，取较小值
		burstLimit = rateLimit
		if burstLimit > 1024*1024 {
			burstLimit = 1024 * 1024
		}
	}

	// 确保突发大小至少为一个合理的最小值
	if burstLimit < 4*1024 {
		burstLimit = 4 * 1024 // 至少 4KB
	}

	// rate.Limit 表示每秒的令牌数
	// 这里我们将 1 个令牌定义为 1 个字节
	r := rate.Limit(rateLimit)

	return &RateLimiter{
		limiter:    rate.NewLimiter(r, int(burstLimit)),
		rateLimit:  rateLimit,
		burstLimit: burstLimit,
		enabled:    true,
	}
}

// Wait 等待获取指定数量的令牌
// 支持上下文取消
func (rl *RateLimiter) Wait(ctx context.Context, n int) error {
	if !rl.enabled || n <= 0 {
		return nil
	}

	// 限制单次等待的令牌数量，避免长时间阻塞
	// 每次最多等待 1 秒的流量
	maxTokensPerWait := int(rl.rateLimit)
	if maxTokensPerWait < defaultBufferSize {
		maxTokensPerWait = defaultBufferSize
	}

	for n > 0 {
		waitN := n
		if waitN > maxTokensPerWait {
			waitN = maxTokensPerWait
		}

		// 检查是否需要等待
		reservation := rl.limiter.ReserveN(time.Now(), waitN)
		if !reservation.OK() {
			// 请求的令牌数超过了突发大小，调整为突发大小
			waitN = rl.limiter.Burst()
			reservation = rl.limiter.ReserveN(time.Now(), waitN)
			if !reservation.OK() {
				// 仍然失败，可能是因为限流器被特殊配置
				// 退化为简单的 sleep 策略
				delay := time.Duration(float64(n) / float64(rl.rateLimit) * float64(time.Second))
				if delay > maxWaitTime {
					delay = maxWaitTime
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(delay):
					return nil
				}
			}
		}

		delay := reservation.Delay()

		// 如果不需要等待，直接返回
		if delay <= 0 {
			n -= waitN
			continue
		}

		// 限制最大等待时间
		if delay > maxWaitTime {
			// 取消这次预约，改为分多次等待
			reservation.Cancel()
			// 计算应该等待多少令牌
			actualWait := int(float64(maxWaitTime) / float64(time.Second) * float64(rl.rateLimit))
			if actualWait < 1 {
				actualWait = 1
			}
			waitN = actualWait

			// 重新预约
			reservation = rl.limiter.ReserveN(time.Now(), waitN)
			if reservation.OK() {
				delay = reservation.Delay()
			} else {
				delay = minWaitTime
			}
		}

		// 等待，支持取消
		select {
		case <-ctx.Done():
			reservation.Cancel()
			return ctx.Err()
		case <-time.After(delay):
			// 等待完成
		}

		n -= waitN
	}

	return nil
}

// Allow 检查是否可以立即获取指定数量的令牌（非阻塞）
func (rl *RateLimiter) Allow(n int) bool {
	if !rl.enabled || n <= 0 {
		return true
	}
	return rl.limiter.AllowN(time.Now(), n)
}

// Limit 返回当前的速率限制（字节/秒）
func (rl *RateLimiter) Limit() int64 {
	return rl.rateLimit
}

// Burst 返回当前的突发限制
func (rl *RateLimiter) Burst() int64 {
	return rl.burstLimit
}

// Enabled 返回是否启用限速
func (rl *RateLimiter) Enabled() bool {
	return rl.enabled
}

// RateLimitedReader 带限速的读取器
// 支持上下文取消
type RateLimitedReader struct {
	reader io.Reader

	// 独立的限流器实例
	limiter *RateLimiter

	// 上下文，用于取消
	ctx context.Context

	// 读取缓冲区大小
	bufferSize int
}

// RateLimitedWriter 带限速的写入器
// 支持上下文取消
type RateLimitedWriter struct {
	writer io.Writer

	// 独立的限流器实例
	limiter *RateLimiter

	// 上下文，用于取消
	ctx context.Context
}

// NewRateLimitedReader 创建带限速的读取器
// 返回的读取器在创建时会复制当前的限速配置，后续配置更新不会影响此读取器
func (s *RateLimitService) NewRateLimitedReader(reader io.Reader, rateLimit int64, burstLimit int64) io.Reader {
	return s.NewRateLimitedReaderWithContext(context.Background(), reader, rateLimit, burstLimit)
}

// NewRateLimitedReaderWithContext 带上下文的限速读取器
func (s *RateLimitService) NewRateLimitedReaderWithContext(ctx context.Context, reader io.Reader, rateLimit int64, burstLimit int64) io.Reader {
	limiter := NewRateLimiter(rateLimit, burstLimit)
	if !limiter.Enabled() {
		// 不限速，直接返回原始 reader
		return reader
	}

	return &RateLimitedReader{
		reader:     reader,
		limiter:    limiter,
		ctx:        ctx,
		bufferSize: defaultBufferSize,
	}
}

// NewRateLimitedWriter 创建带限速的写入器
func (s *RateLimitService) NewRateLimitedWriter(writer io.Writer, rateLimit int64, burstLimit int64) io.Writer {
	return s.NewRateLimitedWriterWithContext(context.Background(), writer, rateLimit, burstLimit)
}

// NewRateLimitedWriterWithContext 带上下文的限速写入器
func (s *RateLimitService) NewRateLimitedWriterWithContext(ctx context.Context, writer io.Writer, rateLimit int64, burstLimit int64) io.Writer {
	limiter := NewRateLimiter(rateLimit, burstLimit)
	if !limiter.Enabled() {
		// 不限速，直接返回原始 writer
		return writer
	}

	return &RateLimitedWriter{
		writer:  writer,
		limiter: limiter,
		ctx:     ctx,
	}
}

// Read 实现 io.Reader 接口
func (r *RateLimitedReader) Read(p []byte) (n int, err error) {
	// 检查上下文是否已取消
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	default:
	}

	// 限制每次读取的大小，以便更精确地控制速度
	readSize := len(p)
	if readSize > r.bufferSize {
		readSize = r.bufferSize
	}

	// 先等待获取令牌
	// 注意：这里我们等待的是最大可能读取的大小
	// 实际读取可能少于这个值，但令牌不会浪费（因为使用的是 Reserve）
	if err := r.limiter.Wait(r.ctx, readSize); err != nil {
		return 0, err
	}

	// 执行实际读取
	n, err = r.reader.Read(p[:readSize])

	// 如果实际读取少于预期，退还多余的令牌
	// 注意：rate.Limiter 的 Reserve 机制不支持退还
	// 但这不影响正确性，只是可能会稍微降低一点速度
	// 因为我们预支了令牌，但实际只用了一部分
	// 长期来看，平均速度仍然是正确的

	return n, err
}

// Write 实现 io.Writer 接口
func (w *RateLimitedWriter) Write(p []byte) (n int, err error) {
	// 检查上下文是否已取消
	select {
	case <-w.ctx.Done():
		return 0, w.ctx.Err()
	default:
	}

	// 分块写入，以便更精确地控制速度
	// 使用限流器的突发大小作为块大小
	chunkSize := w.limiter.Burst()
	if chunkSize <= 0 {
		chunkSize = defaultBufferSize
	}

	total := 0
	remaining := len(p)

	for remaining > 0 {
		// 检查上下文
		select {
		case <-w.ctx.Done():
			return total, w.ctx.Err()
		default:
		}

		// 计算本次写入的大小
		writeSize := remaining
		if writeSize > int(chunkSize) {
			writeSize = int(chunkSize)
		}

		// 等待获取令牌
		if err := w.limiter.Wait(w.ctx, writeSize); err != nil {
			return total, err
		}

		// 执行实际写入
		written, err := w.writer.Write(p[total : total+writeSize])
		total += written

		if err != nil {
			return total, err
		}

		remaining -= written
	}

	return total, nil
}

// GetUploadLimiter 获取上传限流器配置
func (s *RateLimitService) GetUploadLimiter() (rateLimit int64, burstLimit int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.config.EnableUploadLimit {
		return 0, 0
	}
	return s.config.UploadSpeedLimit, s.config.BurstLimit
}

// GetDownloadLimiter 获取下载限流器配置
func (s *RateLimitService) GetDownloadLimiter() (rateLimit int64, burstLimit int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.config.EnableDownloadLimit {
		return 0, 0
	}
	return s.config.DownloadSpeedLimit, s.config.BurstLimit
}

// CreateUploadLimiter 创建上传限流器实例
// 每个传输应该调用此方法获取独立的限流器
func (s *RateLimitService) CreateUploadLimiter() *RateLimiter {
	rateLimit, burstLimit := s.GetUploadLimiter()
	return NewRateLimiter(rateLimit, burstLimit)
}

// CreateDownloadLimiter 创建下载限流器实例
func (s *RateLimitService) CreateDownloadLimiter() *RateLimiter {
	rateLimit, burstLimit := s.GetDownloadLimiter()
	return NewRateLimiter(rateLimit, burstLimit)
}

// LimitUploadReader 为上传流添加限速
func (s *RateLimitService) LimitUploadReader(reader io.Reader) io.Reader {
	rateLimit, burstLimit := s.GetUploadLimiter()
	return s.NewRateLimitedReader(reader, rateLimit, burstLimit)
}

// LimitUploadReaderWithContext 带上下文的上传限速
func (s *RateLimitService) LimitUploadReaderWithContext(ctx context.Context, reader io.Reader) io.Reader {
	rateLimit, burstLimit := s.GetUploadLimiter()
	return s.NewRateLimitedReaderWithContext(ctx, reader, rateLimit, burstLimit)
}

// LimitDownloadReader 为下载流添加限速
func (s *RateLimitService) LimitDownloadReader(reader io.Reader) io.Reader {
	rateLimit, burstLimit := s.GetDownloadLimiter()
	return s.NewRateLimitedReader(reader, rateLimit, burstLimit)
}

// LimitDownloadReaderWithContext 带上下文的下载限速
func (s *RateLimitService) LimitDownloadReaderWithContext(ctx context.Context, reader io.Reader) io.Reader {
	rateLimit, burstLimit := s.GetDownloadLimiter()
	return s.NewRateLimitedReaderWithContext(ctx, reader, rateLimit, burstLimit)
}

// LimitUploadWriter 为上传写入添加限速
func (s *RateLimitService) LimitUploadWriter(writer io.Writer) io.Writer {
	rateLimit, burstLimit := s.GetUploadLimiter()
	return s.NewRateLimitedWriter(writer, rateLimit, burstLimit)
}

// LimitUploadWriterWithContext 带上下文的上传写入限速
func (s *RateLimitService) LimitUploadWriterWithContext(ctx context.Context, writer io.Writer) io.Writer {
	rateLimit, burstLimit := s.GetUploadLimiter()
	return s.NewRateLimitedWriterWithContext(ctx, writer, rateLimit, burstLimit)
}

// LimitDownloadWriter 为下载写入添加限速
func (s *RateLimitService) LimitDownloadWriter(writer io.Writer) io.Writer {
	rateLimit, burstLimit := s.GetDownloadLimiter()
	return s.NewRateLimitedWriter(writer, rateLimit, burstLimit)
}

// LimitDownloadWriterWithContext 带上下文的下载写入限速
func (s *RateLimitService) LimitDownloadWriterWithContext(ctx context.Context, writer io.Writer) io.Writer {
	rateLimit, burstLimit := s.GetDownloadLimiter()
	return s.NewRateLimitedWriterWithContext(ctx, writer, rateLimit, burstLimit)
}

// IsUploadLimited 检查上传是否有限速
func (s *RateLimitService) IsUploadLimited() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config.EnableUploadLimit && s.config.UploadSpeedLimit > 0
}

// IsDownloadLimited 检查下载是否有限速
func (s *RateLimitService) IsDownloadLimited() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config.EnableDownloadLimit && s.config.DownloadSpeedLimit > 0
}

// UpdateRateLimit 动态更新限速配置
// 注意：此更新只影响新创建的限流器，不会影响已存在的传输
func (s *RateLimitService) UpdateRateLimit(uploadLimit int64, downloadLimit int64, burstLimit int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if uploadLimit >= 0 {
		s.config.UploadSpeedLimit = uploadLimit
		s.config.EnableUploadLimit = uploadLimit > 0
	}
	if downloadLimit >= 0 {
		s.config.DownloadSpeedLimit = downloadLimit
		s.config.EnableDownloadLimit = downloadLimit > 0
	}
	if burstLimit > 0 {
		s.config.BurstLimit = burstLimit
	}
}

// GetConfig 获取当前配置快照
func (s *RateLimitService) GetConfig() config.RateLimitConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return *s.config
}

// ReaderWithContext 为 io.Reader 添加上下文支持
// 这是一个辅助类型，用于包装 io.Reader 使其支持上下文取消
type ReaderWithContext struct {
	reader io.Reader
	ctx    context.Context
}

// NewReaderWithContext 创建带上下文的读取器
func NewReaderWithContext(ctx context.Context, reader io.Reader) *ReaderWithContext {
	return &ReaderWithContext{
		reader: reader,
		ctx:    ctx,
	}
}

// Read 实现 io.Reader 接口
func (r *ReaderWithContext) Read(p []byte) (n int, err error) {
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	default:
		return r.reader.Read(p)
	}
}

// WriterWithContext 为 io.Writer 添加上下文支持
type WriterWithContext struct {
	writer io.Writer
	ctx    context.Context
}

// NewWriterWithContext 创建带上下文的写入器
func NewWriterWithContext(ctx context.Context, writer io.Writer) *WriterWithContext {
	return &WriterWithContext{
		writer: writer,
		ctx:    ctx,
	}
}

// Write 实现 io.Writer 接口
func (w *WriterWithContext) Write(p []byte) (n int, err error) {
	select {
	case <-w.ctx.Done():
		return 0, w.ctx.Err()
	default:
		return w.writer.Write(p)
	}
}
