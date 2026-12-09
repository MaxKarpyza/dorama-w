package com.wails.app;

import android.content.Intent;
import android.net.Uri;
import android.os.Build;
import android.os.Environment;
import android.provider.Settings;
import android.util.Log;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import android.webkit.JavascriptInterface;
import android.webkit.WebView;
import androidx.core.content.FileProvider;
import com.wails.app.BuildConfig;

import java.io.File;

/**
 * WailsJSBridge provides the JavaScript interface that allows the web frontend
 * to communicate with the Go backend. This is exposed to JavaScript as the
 * `window.wails` object.
 *
 * Similar to iOS's WKScriptMessageHandler but using Android's addJavascriptInterface.
 */
public class WailsJSBridge {
    private static final String TAG = "WailsJSBridge";
    private static final boolean DEBUG = BuildConfig.DEBUG;
    // Pooled threads avoid unbounded thread creation under high call volume.
    private static final ExecutorService executor = Executors.newCachedThreadPool();

    private final WailsBridge bridge;
    private final WebView webView;
    private final MainActivity activity;

    public WailsJSBridge(WailsBridge bridge, WebView webView, MainActivity activity) {
        this.bridge = bridge;
        this.webView = webView;
        this.activity = activity;
    }

    /**
     * Send a message to Go and return the response synchronously.
     * Called from JavaScript: wails.invoke(message)
     *
     * @param message The message to send (JSON string)
     * @return The response from Go (JSON string)
     */
    @JavascriptInterface
    public String invoke(String message) {
        if (DEBUG) Log.d(TAG, "Invoke called: " + message);
        return bridge.handleMessage(message);
    }

    /**
     * Send a message to Go asynchronously.
     * The response will be sent back via a callback.
     * Called from JavaScript: wails.invokeAsync(callbackId, message)
     *
     * @param callbackId The callback ID to use for the response
     * @param message The message to send (JSON string)
     */
    @JavascriptInterface
    public void invokeAsync(final String callbackId, final String payload) {
        if (DEBUG) Log.d(TAG, "InvokeAsync called: " + payload);

        // Handle off the JS thread so we don't block the WebView.
        executor.execute(() -> {
            try {
                String response = bridge.handleRuntimeCall(payload);
                sendCallback(callbackId, response, null);
            } catch (Exception e) {
                Log.e(TAG, "Error in async invoke", e);
                sendCallback(callbackId, null, e.getMessage());
            }
        });
    }

    /**
     * Log a message from JavaScript to Android's logcat
     * Called from JavaScript: wails.log(level, message)
     *
     * @param level The log level (debug, info, warn, error)
     * @param message The message to log
     */
    @JavascriptInterface
    public void log(String level, String message) {
        switch (level.toLowerCase()) {
            case "debug":
                Log.d(TAG + "/JS", message);
                break;
            case "info":
                Log.i(TAG + "/JS", message);
                break;
            case "warn":
                Log.w(TAG + "/JS", message);
                break;
            case "error":
                Log.e(TAG + "/JS", message);
                break;
            default:
                Log.v(TAG + "/JS", message);
                break;
        }
    }

    /**
     * Get the platform name
     * Called from JavaScript: wails.platform()
     *
     * @return "android"
     */
    @JavascriptInterface
    public String platform() {
        return "android";
    }

    /**
     * Check if we're running in debug mode
     * Called from JavaScript: wails.isDebug()
     *
     * @return true if debug build, false otherwise
     */
    @JavascriptInterface
    public boolean isDebug() {
        return BuildConfig.DEBUG;
    }

    /**
     * Есть ли у приложения доступ ко всем файлам (Android 11+).
     * Called from JavaScript: wails.hasAllFilesAccess()
     *
     * @return true, если доступ разрешён (или ОС older Android 11, где он не нужен)
     */
    @JavascriptInterface
    public boolean hasAllFilesAccess() {
        return Build.VERSION.SDK_INT < Build.VERSION_CODES.R || Environment.isExternalStorageManager();
    }

    /**
     * Открыть системный экран «Доступ ко всем файлам».
     * Called from JavaScript: wails.requestAllFilesAccess()
     *
     * @return true, если экран настроек удалось открыть
     */
    @JavascriptInterface
    public boolean requestAllFilesAccess() {
        if (hasAllFilesAccess()) return true;
        if (activity == null) return false;
        try {
            Intent intent = new Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                    Uri.parse("package:" + activity.getPackageName()));
            return startOnUiThread(() -> activity.startActivity(intent));
        } catch (Exception e) {
            Log.e(TAG, "requestAllFilesAccess: " + e);
            return false;
        }
    }

    /**
     * Открыть видеофайл во внешнем приложении (плеер файлов).
     * Called from JavaScript: wails.openVideoExternal(path)
     *
     * @return true, если выбор приложения удалось показать
     */
    @JavascriptInterface
    public boolean openVideoExternal(final String path) {
        if (path == null || path.isEmpty() || activity == null) return false;
        try {
            File file = new File(path);
            if (!file.isFile()) {
                Log.w(TAG, "openVideoExternal: нет файла " + path);
                return false;
            }
            Uri uri = FileProvider.getUriForFile(activity,
                    activity.getPackageName() + ".fileprovider", file);
            Intent view = new Intent(Intent.ACTION_VIEW);
            view.setDataAndType(uri, MainActivity.videoMimeForName(file.getName()));
            view.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
            Intent chooser = Intent.createChooser(view, null);
            chooser.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
            return startOnUiThread(() -> activity.startActivity(chooser));
        } catch (Exception e) {
            Log.e(TAG, "openVideoExternal: " + e);
            return false;
        }
    }

    /**
     * Полноэкранный режим плеера (ландшафт, скрытые панели, включённый экран).
     * Called from JavaScript: wails.setFullscreen(on)
     *
     * @return true, если состояние удалось применить
     */
    @JavascriptInterface
    public boolean setFullscreen(final boolean on) {
        if (activity == null) return false;
        try {
            return startOnUiThread(() -> activity.setPlayerFullscreen(on));
        } catch (Exception e) {
            Log.e(TAG, "setFullscreen: " + e);
            return false;
        }
    }

    /**
     * Открыть нативный плеер (LibVLC) с очередью серий.
     * Called from JavaScript: wails.openNativePlayer(playlistJson)
     *
     * @param playlistJson JSON вида {"items":[...],"startIndex":0}
     * @return true, если активность удалось запустить
     */
    @JavascriptInterface
    public boolean openNativePlayer(final String playlistJson) {
        if (playlistJson == null || playlistJson.isEmpty() || activity == null) return false;
        try {
            Intent intent = new Intent(activity, PlayerActivity.class);
            intent.putExtra(PlayerActivity.EXTRA_PLAYLIST, playlistJson);
            return startOnUiThread(() -> activity.startActivity(intent));
        } catch (Exception e) {
            Log.e(TAG, "openNativePlayer: " + e);
            return false;
        }
    }

    /**
     * Выполняет действие на UI-потоке и ждёт результата: JS-мост зовётся из
     * фонового потока WebView, а startActivity должен идти с главного.
     */
    private boolean startOnUiThread(final Runnable action) {
        final boolean[] ok = {false};
        final CountDownLatch done = new CountDownLatch(1);
        activity.runOnUiThread(() -> {
            try {
                action.run();
                ok[0] = true;
            } catch (Exception e) {
                Log.e(TAG, "startOnUiThread: " + e);
            } finally {
                done.countDown();
            }
        });
        try {
            done.await(2, TimeUnit.SECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
        return ok[0];
    }

    /**
     * Send a callback response to JavaScript
     */
    private void sendCallback(String callbackId, String result, String error) {
        final String js;
        if (error != null) {
            js = String.format(
                    "window._wailsAndroidCallback && window._wailsAndroidCallback('%s', null, '%s');",
                    escapeJsString(callbackId),
                    escapeJsString(error)
            );
        } else {
            js = String.format(
                    "window._wailsAndroidCallback && window._wailsAndroidCallback('%s', '%s', null);",
                    escapeJsString(callbackId),
                    escapeJsString(result != null ? result : "")
            );
        }

        webView.post(() -> webView.evaluateJavascript(js, null));
    }

    private String escapeJsString(String str) {
        if (str == null) return "";
        return str.replace("\\", "\\\\")
                .replace("'", "\\'")
                .replace("\n", "\\n")
                .replace("\r", "\\r")
                // JS line terminators (U+2028/U+2029) must be escaped too; built via
                // (char) casts so the Java lexer does not reinterpret them as newlines.
                .replace(String.valueOf((char) 0x2028), "\\u2028")
                .replace(String.valueOf((char) 0x2029), "\\u2029");
    }
}
