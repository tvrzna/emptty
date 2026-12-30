package src

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const (
	loginRetryFileBase = "/tmp/emptty/login-retry-"
)

// AuthHandle interface defines handle for authorization
type authHandle interface {
	usr() *sysuser
	authUser(*config)
	closeAuth()
	defineSpecificEnvVariables()
	openAuthSession(string) error
	getCommand() string
	wasInteractive() bool
}

// Login into graphical environment
func login(conf *config, h *sessionHandle) string {
	h.auth = auth(conf)
	if h.auth != nil && h.auth.getCommand() != "" {
		return h.auth.getCommand()
	}

	if err := handleLoginRetries(conf, &DefaultLoginRetryPathProvider{}, h.auth.wasInteractive()); err != nil {
		h.auth.closeAuth()
		handleStrErr("Exceeded maximum number of allowed login retries in short period.")
		return ""
	}

	d := processDesktopSelection(h.auth, conf)
	if h.interrupted {
		return ""
	}

	runDisplayScript(conf.DisplayStartScript)

	if err := h.auth.openAuthSession(d.env.sessionType()); err != nil {
		h.auth.closeAuth()
		handleStrErr("No active transaction")
		return ""
	}

	h.session = createSession(h.auth, d, conf)
	h.session.start()

	h.auth.closeAuth()

	runDisplayScript(conf.DisplayStopScript)

	return ""
}

// Process whole desktop load, selection and last used save.
func processDesktopSelection(auth authHandle, conf *config) *desktop {
	usr := auth.usr()
	d, usrLang := loadUserDesktop(usr.homedir)

	if d == nil || d.selection != SelectionFalse {
		selectedDesktop, lastDesktop := selectDesktop(auth, conf, d)
		if isLastDesktopForSave(usr, lastDesktop, selectedDesktop) {
			setUserLastSession(usr, selectedDesktop)
		}

		if d != nil && d.selection != SelectionFalse {
			d.child = selectedDesktop
			d.env = d.child.env
		} else {
			d = selectedDesktop
		}
	}

	if usrLang != "" {
		conf.UserLang = usrLang
	}

	return d
}

// Runs display script, if defined
func runDisplayScript(scriptPath string) {
	if scriptPath != "" {
		if fileIsExecutable(scriptPath) {
			if err := exec.Command(scriptPath).Run(); err != nil {
				logPrint(err)
			}
		} else {
			logPrint(scriptPath + " is not executable.")
		}
	}
}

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
	}

	result := []byte(strconv.Itoa(retries) + ":")
	result = strconv.AppendFloat(result, time, 'f', -1, 64)
	if err := os.WriteFile(path, result, 0600); err != nil {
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
