package src

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	loginRetryFileBase = "/run/emptty/login-retry-"
)

// Handles keeping information about last login with retry.
func handleLoginRetries(conf *config, retryProvider LoginRetryPathProvider, wasInteractive bool) (result error) {
	// interactive login retries or infinite retries will return to avoid writing into file
	if wasInteractive || conf.AutologinMaxRetry < 0 {
		return nil
	}

	if conf.AutologinMaxRetry >= 0 {
		retriesPath := retryProvider.getLoginRetryPath(conf)
		retries, lastTime := readRetryFile(retriesPath)

		// Check if last retry was within last X seconds defined by AutologinRetryPeriod
		currTime := getUptime()
		limit := currTime - float64(conf.AutologinRtryPeriod)
		if lastTime >= limit {
			retries++

			if retries >= conf.AutologinMaxRetry {
				result = errors.New("exceeded maximum number of allowed login retries in short period")
				retries = 0
			}
		}
		writeRetryFile(retriesPath, retries, currTime)
	}

	return result
}

// Parse the retry file at the given path and return time and retry count
func readRetryFile(path string) (retries int, time float64) {
	content, err := os.ReadFile(path)
	if err != nil {
		return retries, time
	}
	contentSlice := strings.Split(string(content), ":")
	contentSliceLen := len(contentSlice)

	if contentSliceLen > 0 && contentSliceLen <= 2 {
		retries, _ = strconv.Atoi(strings.TrimSpace(contentSlice[0]))
		if contentSliceLen == 2 {
			time, _ = strconv.ParseFloat(strings.TrimSpace(contentSlice[1]), 64)
		}
	} else {
		logPrint("Unable to parse the user login retry file")
	}

	return retries, time
}

// Write the given retry count and time to a file at the given path
func writeRetryFile(path string, retries int, time float64) {
	if err := mkDirsForFile(path, 0700); err != nil {
		logPrint(err)
		return
	}

	result := []byte(strconv.Itoa(retries) + ":")
	result = strconv.AppendFloat(result, time, 'f', -1, 64)

	fd, err := unix.Open(
		path,
		unix.O_WRONLY|unix.O_CREAT|unix.O_TRUNC|unix.O_NOFOLLOW|unix.O_CLOEXEC,
		0600,
	)
	if err != nil {
		logPrint(err)
		return
	}

	file := os.NewFile(uintptr(fd), path)
	defer file.Close()

	if _, err := file.Write(result); err != nil {
		logPrint(err)
	}
}

// Attempt to fetch the current device uptime
func getUptime() (uptime float64) {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		logPrint("Unable to read /proc/uptime")
		return 0
	}

	slice := strings.Split(string(data), " ")
	uptime, err = strconv.ParseFloat(slice[0], 64)
	if err != nil {
		logPrint("Unable to parse uptime value")
		return 0
	}

	return uptime
}

type LoginRetryPathProvider interface {
	getLoginRetryPath(conf *config) string
}

type DefaultLoginRetryPathProvider struct {
}

// Return a tty specific retry file path, future proofing for multi-seat
func (r *DefaultLoginRetryPathProvider) getLoginRetryPath(conf *config) string {
	return loginRetryFileBase + conf.strTTY()
}
