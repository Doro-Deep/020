package service

import (
	"distributed-file-storage/internal/config"
	"io"
	"time"
)

// RateLimitService 限速服务
// 负责上传和下载的流量控制
type RateLimitService struct {
	config *config.RateLimitConfig
}

// NewRateLimitService 创建限速服务实例
func NewRateLimitService(cfg *config.RateLimitConfig) *RateLimitService {
	return &RateLimitService{
		config: cfg,
	}
}

// RateLimitedReader 带限速的读取器
// 用于控制上传和下载速度
type RateLimitedReader struct {
	reader     io.Reader
	rateLimit  int64        // 字节/秒
	burstLimit int64        // 突发流量限制
	lastRead   time.Time    // 上次读取时间
	bytesRead  int64        // 当前周期已读取字节数
}

// RateLimitedWriter 带限速的写入器
type RateLimitedWriter struct {
	writer     io.Writer
	rateLimit  int64
	burstLimit int64
	lastWrite  time.Time
	bytesWritten int64
}

// NewRateLimitedReader 创建带限速的读取器
// rateLimit: 速度限制（字节/秒），0表示不限制
// burstLimit: 突发流量限制（字节）
func (s *RateLimitService) NewRateLimitedReader(reader io.Reader, rateLimit int64, burstLimit int64) io.Reader {
	if rateLimit <= 0 {
		return reader
	}

	if burstLimit <= 0 {
		burstLimit = rateLimit // 默认突发限制等于每秒限制
	}

	return &RateLimitedReader{
		reader:     reader,
		rateLimit:  rateLimit,
		burstLimit: burstLimit,
		lastRead:   time.Now(),
	}
}

// NewRateLimitedWriter 创建带限速的写入器
func (s *RateLimitService) NewRateLimitedWriter(writer io.Writer, rateLimit int64, burstLimit int64) io.Writer {
	if rateLimit <= 0 {
		return writer
	}

	if burstLimit <= 0 {
		burstLimit = rateLimit
	}

	return &RateLimitedWriter{
		writer:     writer,
		rateLimit:  rateLimit,
		burstLimit: burstLimit,
		lastWrite:  time.Now(),
	}
}

// Read 实现io.Reader接口
func (r *RateLimitedReader) Read(p []byte) (n int, err error) {
	// 计算当前时间周期内允许读取的字节数
	now := time.Now()
	elapsed := now.Sub(r.lastRead)

	// 如果超过1秒，重置计数器
	if elapsed >= time.Second {
		r.bytesRead = 0
		r.lastRead = now
	}

	// 计算可读取的最大字节数
	maxRead := r.rateLimit - r.bytesRead
	if maxRead <= 0 {
		// 已达到限速，等待
		waitTime := time.Second - elapsed
		if waitTime > 0 {
			time.Sleep(waitTime)
		}
		r.bytesRead = 0
		r.lastRead = time.Now()
		maxRead = r.rateLimit
	}

	// 限制每次读取的大小
	readSize := int64(len(p))
	if readSize > maxRead {
		readSize = maxRead
	}
	if readSize > r.burstLimit {
		readSize = r.burstLimit
	}

	// 实际读取
	n, err = r.reader.Read(p[:readSize])
	if n > 0 {
		r.bytesRead += int64(n)
	}

	return n, err
}

// Write 实现io.Writer接口
func (w *RateLimitedWriter) Write(p []byte) (n int, err error) {
	now := time.Now()
	elapsed := now.Sub(w.lastWrite)

	if elapsed >= time.Second {
		w.bytesWritten = 0
		w.lastWrite = now
	}

	// 分块写入以控制速度
	remaining := len(p)
	offset := 0

	for remaining > 0 {
		now = time.Now()
		elapsed = now.Sub(w.lastWrite)

		if elapsed >= time.Second {
			w.bytesWritten = 0
			w.lastWrite = now
		}

		// 计算本次可写入的最大字节数
		maxWrite := w.rateLimit - w.bytesWritten
		if maxWrite <= 0 {
			waitTime := time.Second - elapsed
			if waitTime > 0 {
				time.Sleep(waitTime)
			}
			w.bytesWritten = 0
			w.lastWrite = time.Now()
			maxWrite = w.rateLimit
		}

		// 限制每次写入的大小
		writeSize := int64(remaining)
		if writeSize > maxWrite {
			writeSize = maxWrite
		}
		if writeSize > w.burstLimit {
			writeSize = w.burstLimit
		}

		// 实际写入
		written, err := w.writer.Write(p[offset : offset+int(writeSize)])
		if err != nil {
			return n + written, err
		}

		n += written
		offset += written
		remaining -= written
		w.bytesWritten += int64(written)
	}

	return n, nil
}

// GetUploadLimiter 获取上传限流器
func (s *RateLimitService) GetUploadLimiter() (int64, int64) {
	if !s.config.EnableUploadLimit {
		return 0, 0
	}
	return s.config.UploadSpeedLimit, s.config.BurstLimit
}

// GetDownloadLimiter 获取下载限流器
func (s *RateLimitService) GetDownloadLimiter() (int64, int64) {
	if !s.config.EnableDownloadLimit {
		return 0, 0
	}
	return s.config.DownloadSpeedLimit, s.config.BurstLimit
}

// LimitUploadReader 为上传流添加限速
func (s *RateLimitService) LimitUploadReader(reader io.Reader) io.Reader {
	rateLimit, burstLimit := s.GetUploadLimiter()
	return s.NewRateLimitedReader(reader, rateLimit, burstLimit)
}

// LimitDownloadReader 为下载流添加限速
func (s *RateLimitService) LimitDownloadReader(reader io.Reader) io.Reader {
	rateLimit, burstLimit := s.GetDownloadLimiter()
	return s.NewRateLimitedReader(reader, rateLimit, burstLimit)
}

// LimitUploadWriter 为上传写入添加限速
func (s *RateLimitService) LimitUploadWriter(writer io.Writer) io.Writer {
	rateLimit, burstLimit := s.GetUploadLimiter()
	return s.NewRateLimitedWriter(writer, rateLimit, burstLimit)
}

// LimitDownloadWriter 为下载写入添加限速
func (s *RateLimitService) LimitDownloadWriter(writer io.Writer) io.Writer {
	rateLimit, burstLimit := s.GetDownloadLimiter()
	return s.NewRateLimitedWriter(writer, rateLimit, burstLimit)
}

// IsUploadLimited 检查上传是否有限速
func (s *RateLimitService) IsUploadLimited() bool {
	return s.config.EnableUploadLimit && s.config.UploadSpeedLimit > 0
}

// IsDownloadLimited 检查下载是否有限速
func (s *RateLimitService) IsDownloadLimited() bool {
	return s.config.EnableDownloadLimit && s.config.DownloadSpeedLimit > 0
}

// UpdateRateLimit 动态更新限速配置
func (s *RateLimitService) UpdateRateLimit(uploadLimit int64, downloadLimit int64, burstLimit int64) {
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
