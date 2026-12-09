package com.wails.app;

import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.util.Log;
import android.view.View;
import android.view.WindowManager;
import android.widget.SeekBar;
import android.widget.TextView;

import androidx.annotation.Nullable;
import androidx.appcompat.app.AlertDialog;
import androidx.appcompat.app.AppCompatActivity;

import org.json.JSONArray;
import org.json.JSONObject;
import org.videolan.libvlc.LibVLC;
import org.videolan.libvlc.Media;
import org.videolan.libvlc.MediaPlayer;
import org.videolan.libvlc.util.VLCVideoLayout;

import java.io.File;
import java.io.FileOutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/**
 * Нативный плеер на LibVLC: карточка-диалог поверх приложения (видео 16:9,
 * свои контролы, очередь серий). Запускается из JS через
 * wails.openNativePlayer(playlist), а позиции серий по возврате в приложение
 * пишет в player_return.json — MainActivity читает этот файл в onResume и
 * отдаёт его в JS событием "player:return".
 */
public class PlayerActivity extends AppCompatActivity {
    private static final String TAG = "PlayerActivity";

    /** Intent extra: JSON плейлиста {"items":[...],"startIndex":0}. */
    static final String EXTRA_PLAYLIST = "playlist";
    /** Файл с позициями для MainActivity; читается и удаляется на onResume. */
    static final String RETURN_FILE = "player_return.json";

    private static final float[] RATES = {0.75f, 1f, 1.25f, 1.5f, 2f};

    private final List<JSONObject> items = new ArrayList<>();
    private long[] positions = new long[0];
    private long[] durations = new long[0];
    private boolean[] finished = new boolean[0];
    private int index = 0;
    private float rate = 1f;

    private LibVLC libVlc;
    private MediaPlayer player;
    private Media media;
    private VLCVideoLayout videoLayout;

    private TextView titleView;
    private TextView timeView;
    private TextView playView;
    private TextView speedView;
    private SeekBar seekBar;

    private boolean userSeeking = false;
    private boolean released = false;
    private long pendingSeekMs = 0;
    /**
     * Позиции уже записаны для текущего ухода из активности. Нужен, потому что
     * onDestroy идёт уже ПОСЛЕ MainActivity.onResume: повторная запись оставила
     * бы устаревший player_return.json, и он пришёл бы событием ещё раз.
     */
    private boolean returnSaved = false;

    @Override
    protected void onCreate(@Nullable Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        setFinishOnTouchOutside(false);
        setContentView(R.layout.activity_player);
        applyDialogSize();

        if (!readPlaylist(getIntent())) {
            Log.w(TAG, "пустой плейлист, закрываемся");
            finish();
            return;
        }
        bindViews();
        createPlayer();
        // SurfaceView получает валидную поверхность только после раскладки:
        // attachViews в onCreate оставляет чёрный экран.
        videoLayout.post(() -> {
            if (released || player == null) return;
            player.attachViews(videoLayout, null, true, false);
            playIndex(index, positions[index]);
        });
    }

    /**
     * Карточка-диалог: ширина 92% экрана (не больше 560dp), высота видео —
     * 16:9 от ширины. Пересчитывается при повороте.
     */
    private void applyDialogSize() {
        int screenW = getResources().getDisplayMetrics().widthPixels;
        int margin = dp(16);
        int width = Math.min(screenW - margin * 2, dp(560));
        getWindow().setLayout(width, WindowManager.LayoutParams.WRAP_CONTENT);
        View box = findViewById(R.id.video_box);
        if (box != null) {
            box.getLayoutParams().height = Math.round(width * 9f / 16f);
            box.requestLayout();
        }
    }

    private int dp(int value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    @Override
    public void onConfigurationChanged(android.content.res.Configuration config) {
        super.onConfigurationChanged(config);
        applyDialogSize();
    }

    /** Разбирает Intent extra "playlist"; false — если данных нет. */
    private boolean readPlaylist(@Nullable Intent intent) {
        String json = intent != null ? intent.getStringExtra(EXTRA_PLAYLIST) : null;
        if (json == null || json.isEmpty()) return false;
        try {
            JSONObject root = new JSONObject(json);
            JSONArray array = root.optJSONArray("items");
            if (array == null) return false;
            for (int i = 0; i < array.length(); i++) {
                JSONObject item = array.optJSONObject(i);
                if (item != null) items.add(item);
            }
            if (items.isEmpty()) return false;
            positions = new long[items.size()];
            durations = new long[items.size()];
            finished = new boolean[items.size()];
            for (int i = 0; i < items.size(); i++) {
                JSONObject item = items.get(i);
                positions[i] = Math.max(0, item.optLong("positionMs", 0));
                durations[i] = Math.max(0, item.optLong("durationMs", 0));
            }
            index = Math.max(0, Math.min(root.optInt("startIndex", 0), items.size() - 1));
            return true;
        } catch (Exception e) {
            Log.e(TAG, "readPlaylist: " + e);
            return false;
        }
    }

    private void bindViews() {
        videoLayout = findViewById(R.id.video_layout);
        titleView = findViewById(R.id.txt_title);
        timeView = findViewById(R.id.txt_time);
        playView = findViewById(R.id.btn_play);
        speedView = findViewById(R.id.btn_speed);
        seekBar = findViewById(R.id.seek);
        speedView.setText(formatRate(rate));

        findViewById(R.id.btn_back).setOnClickListener(v -> finish());
        findViewById(R.id.btn_play).setOnClickListener(v -> togglePlay());
        findViewById(R.id.btn_prev).setOnClickListener(v -> playPrevious());
        findViewById(R.id.btn_next).setOnClickListener(v -> playNext());
        findViewById(R.id.btn_speed).setOnClickListener(v -> cycleRate());
        findViewById(R.id.btn_sub).setOnClickListener(v -> showTracksDialog(false));
        findViewById(R.id.btn_audio).setOnClickListener(v -> showTracksDialog(true));

        seekBar.setOnSeekBarChangeListener(new SeekBar.OnSeekBarChangeListener() {
            @Override
            public void onProgressChanged(SeekBar bar, int progress, boolean fromUser) {
                if (fromUser) {
                    timeView.setText(formatTime(progress) + " / " + formatTime(bar.getMax()));
                }
            }

            @Override
            public void onStartTrackingTouch(SeekBar bar) {
                userSeeking = true;
            }

            @Override
            public void onStopTrackingTouch(SeekBar bar) {
                userSeeking = false;
                if (player != null && !released) player.setTime(bar.getProgress());
            }
        });
    }

    /**
     * VLCVideoLayout иногда оставляет SurfaceView размером с видео (например,
     * 560x315 в карточке 996x560), и картинка выглядит маленькой. Растягиваем
     * поверхность на всю карточку — LibVLC вписывает кадр по BEST_FIT.
     */
    private void stretchVideoSurface(View v) {
        if (v instanceof android.view.SurfaceView) {
            android.view.ViewGroup.LayoutParams lp = v.getLayoutParams();
            if (lp != null) {
                lp.width = android.view.ViewGroup.LayoutParams.MATCH_PARENT;
                lp.height = android.view.ViewGroup.LayoutParams.MATCH_PARENT;
                v.setLayoutParams(lp);
            }
        }
        if (v instanceof android.view.ViewGroup) {
            android.view.ViewGroup g = (android.view.ViewGroup) v;
            for (int i = 0; i < g.getChildCount(); i++) stretchVideoSurface(g.getChildAt(i));
        }
    }

    private void createPlayer() {
        ArrayList<String> options = new ArrayList<>();
        // Смена скорости не должна менять высоту звука.
        options.add("--audio-time-stretch");
        libVlc = new LibVLC(this, options);
        player = new MediaPlayer(libVlc);
        player.setEventListener(this::onPlayerEvent);
    }

    /** Открывает серию с индексом newIndex и перематывает на startMs. */
    private void playIndex(int newIndex, long startMs) {
        if (released || player == null) return;
        if (newIndex < 0 || newIndex >= items.size()) return;

        saveCurrentPosition();
        try {
            player.stop();
        } catch (Exception e) {
            Log.w(TAG, "player.stop: " + e);
        }
        releaseMedia();

        index = newIndex;
        JSONObject item = items.get(index);
        pendingSeekMs = Math.max(0, startMs);
        titleView.setText(titleFor(item));
        timeView.setText(formatTime(pendingSeekMs) + " / " + formatTime(durations[index]));
        seekBar.setProgress(0);

        try {
            media = new Media(libVlc, Uri.fromFile(new File(item.optString("path", ""))));
            player.setMedia(media);
            // Дорожку добавляем слагом, а не строкой :sub-file= — путь с
            // пробелами и кириллицей не ломает разбор опций.
            String subtitle = item.optString("subtitlePath", "");
            File subtitleFile = subtitle.isEmpty() ? null : new File(subtitle);
            if (subtitleFile != null && subtitleFile.isFile()) {
                player.addSlave(Media.Slave.Type.Subtitle,
                        Uri.fromFile(subtitleFile), true);
            }
            player.setRate(rate);
            player.play();
        } catch (Exception e) {
            Log.e(TAG, "playIndex(" + index + "): " + e);
        }
        updatePlayButton();
    }

    private void onPlayerEvent(MediaPlayer.Event event) {
        switch (event.type) {
            case MediaPlayer.Event.Playing:
                runOnUiThread(() -> {
                    updatePlayButton();
                    if (player != null && !released) {
                        // Вписываем кадр в карточку: до старта вывода LibVLC
                        // игнорирует масштаб и оставляет SurfaceView размером
                        // с видео — растягиваем его на всю карточку.
                        player.setVideoScale(MediaPlayer.ScaleType.SURFACE_BEST_FIT);
                        stretchVideoSurface(videoLayout);
                    }
                    if (pendingSeekMs > 0 && player != null && !released) {
                        player.setTime(pendingSeekMs);
                        pendingSeekMs = 0;
                    }
                });
                break;
            case MediaPlayer.Event.Paused:
                runOnUiThread(() -> {
                    updatePlayButton();
                    saveCurrentPosition();
                });
                break;
            case MediaPlayer.Event.TimeChanged: {
                final long time = event.getTimeChanged();
                runOnUiThread(() -> onTimeChanged(time));
                break;
            }
            case MediaPlayer.Event.LengthChanged: {
                final long length = event.getLengthChanged();
                runOnUiThread(() -> onLengthChanged(length));
                break;
            }
            case MediaPlayer.Event.EndReached:
                runOnUiThread(this::onEndReached);
                break;
            case MediaPlayer.Event.EncounteredError:
                runOnUiThread(() -> Log.e(TAG, "ошибка воспроизведения, серия " + (index + 1)));
                break;
            default:
                break;
        }
    }

    private void onTimeChanged(long time) {
        if (userSeeking) return;
        long length = durations[index] > 0 ? durations[index]
                : (player != null && !released ? player.getLength() : 0);
        if (length > 0) {
            if (seekBar.getMax() != (int) length) seekBar.setMax((int) length);
            seekBar.setProgress((int) Math.min(time, length));
        }
        timeView.setText(formatTime(time) + " / " + formatTime(length));
    }

    private void onLengthChanged(long length) {
        if (length <= 0) return;
        if (index >= 0 && index < durations.length) durations[index] = length;
        seekBar.setMax((int) length);
    }

    /** Конец серии: следующая автоматически, на последней — выход в приложение. */
    private void onEndReached() {
        if (index < 0 || index >= items.size()) return;
        finished[index] = true;
        if (durations[index] > 0) positions[index] = durations[index];
        if (index + 1 < items.size()) {
            playIndex(index + 1, positions[index + 1]);
        } else {
            saveReturn();
            finish();
        }
    }

    private void togglePlay() {
        if (player == null || released) return;
        if (player.isPlaying()) player.pause();
        else player.play();
        updatePlayButton();
    }

    private void updatePlayButton() {
        boolean playing = player != null && !released && player.isPlaying();
        playView.setText(playing ? R.string.player_pause : R.string.player_play);
    }

    /** Скорость по кругу: 0.75 → 1 → 1.25 → 1.5 → 2. */
    private void cycleRate() {
        int next = 0;
        for (int i = 0; i < RATES.length; i++) {
            if (Math.abs(RATES[i] - rate) < 0.01f) {
                next = (i + 1) % RATES.length;
                break;
            }
        }
        rate = RATES[next];
        if (player != null && !released) player.setRate(rate);
        speedView.setText(formatRate(rate));
    }

    private void playNext() {
        if (index + 1 < items.size()) playIndex(index + 1, positions[index + 1]);
    }

    private void playPrevious() {
        if (index > 0) playIndex(index - 1, positions[index - 1]);
    }

    /** Диалог выбора аудиодорожки (audio=true) или субтитров, включая «выкл». */
    private void showTracksDialog(boolean audio) {
        if (player == null || released) return;
        MediaPlayer.TrackDescription[] tracks =
                audio ? player.getAudioTracks() : player.getSpuTracks();
        if (tracks == null || tracks.length == 0) return;
        int current = audio ? player.getAudioTrack() : player.getSpuTrack();

        List<String> names = new ArrayList<>();
        List<Integer> ids = new ArrayList<>();
        if (!audio) {
            names.add(getString(R.string.player_sub_off));
            ids.add(-1);
        }
        for (MediaPlayer.TrackDescription track : tracks) {
            if (track.id == -1) continue; // -1 = дорожка выключена
            names.add(track.name != null ? track.name : getString(R.string.player_track, track.id));
            ids.add(track.id);
        }
        if (names.isEmpty()) return;
        int checked = -1;
        for (int i = 0; i < ids.size(); i++) {
            if (ids.get(i) == current) checked = i;
        }

        new AlertDialog.Builder(this)
                .setTitle(audio ? R.string.player_title_audio : R.string.player_title_sub)
                .setSingleChoiceItems(names.toArray(new String[0]), checked, (dialog, which) -> {
                    int id = ids.get(which);
                    if (audio) player.setAudioTrack(id);
                    else player.setSpuTrack(id);
                    dialog.dismiss();
                })
                .setNegativeButton(android.R.string.cancel, null)
                .show();
    }

    private String titleFor(JSONObject item) {
        String title = item.optString("title", "");
        if (title.isEmpty()) title = new File(item.optString("path", "")).getName();
        int season = item.optInt("season", 0);
        int episode = item.optInt("episode", 0);
        if (season > 0 || episode > 0) title = title + "  ·  S" + season + "E" + episode;
        return title;
    }

    private static String formatTime(long ms) {
        long total = Math.max(0, ms) / 1000;
        long h = total / 3600;
        long m = (total % 3600) / 60;
        long s = total % 60;
        if (h > 0) return String.format(Locale.US, "%d:%02d:%02d", h, m, s);
        return String.format(Locale.US, "%02d:%02d", m, s);
    }

    private static String formatRate(float value) {
        return (value == Math.round(value) ? String.valueOf((int) value) : String.valueOf(value)) + "x";
    }

    private void saveCurrentPosition() {
        if (released || player == null || index < 0 || index >= items.size()) return;
        try {
            long time = player.getTime();
            long length = player.getLength();
            if (time > 0) positions[index] = time;
            if (length > 0) durations[index] = length;
        } catch (Exception e) {
            Log.w(TAG, "saveCurrentPosition: " + e);
        }
    }

    /**
     * Пишет позиции серий в player_return.json атомарно (временный файл +
     * rename). MainActivity читает файл в onResume и отдаёт его в JS.
     */
    private void saveReturn() {
        if (items.isEmpty()) return;
        saveCurrentPosition();
        File dir = getFilesDir();
        File target = new File(dir, RETURN_FILE);
        File tmp = new File(dir, RETURN_FILE + ".tmp");
        try {
            JSONArray array = new JSONArray();
            for (int i = 0; i < items.size(); i++) {
                JSONObject item = items.get(i);
                JSONObject out = new JSONObject();
                out.put("id", item.optLong("id", 0));
                out.put("titleId", item.optString("titleId", ""));
                out.put("season", item.optInt("season", 0));
                out.put("episode", item.optInt("episode", 0));
                out.put("path", item.optString("path", ""));
                out.put("positionMs", positions[i]);
                out.put("durationMs", durations[i]);
                out.put("finished", finished[i]);
                array.put(out);
            }
            JSONObject root = new JSONObject();
            root.put("items", array);
            root.put("currentIndex", index);

            byte[] bytes = root.toString().getBytes(StandardCharsets.UTF_8);
            try (FileOutputStream out = new FileOutputStream(tmp)) {
                out.write(bytes);
                out.getFD().sync();
            }
            if (!tmp.renameTo(target)) {
                // На части ФС rename поверх существующего файла не срабатывает.
                if (target.exists()) target.delete();
                if (!tmp.renameTo(target)) Log.w(TAG, "saveReturn: rename не удался");
            }
        } catch (Exception e) {
            Log.e(TAG, "saveReturn: " + e);
        }
    }

    private void releaseMedia() {
        if (media == null) return;
        try {
            media.release();
        } catch (Exception e) {
            Log.w(TAG, "media.release: " + e);
        }
        media = null;
    }

    private void releasePlayer() {
        if (released) return;
        released = true;
        try {
            if (player != null) {
                player.setEventListener(null);
                player.stop();
                player.detachViews();
                player.release();
            }
        } catch (Exception e) {
            Log.w(TAG, "release player: " + e);
        }
        player = null;
        releaseMedia();
        try {
            if (libVlc != null) libVlc.release();
        } catch (Exception e) {
            Log.w(TAG, "release libvlc: " + e);
        }
        libVlc = null;
    }

    @Override
    protected void onResume() {
        super.onResume();
        returnSaved = false;
    }

    @Override
    protected void onPause() {
        super.onPause();
        // Уходя в фон, останавливаем воспроизведение и фиксируем позиции:
        // MainActivity читает их сразу после нашего onPause.
        try {
            if (player != null && !released && player.isPlaying()) player.pause();
        } catch (Exception e) {
            Log.w(TAG, "pause в onPause: " + e);
        }
        saveReturnOnce();
    }

    @Override
    protected void onStop() {
        super.onStop();
        saveReturnOnce();
    }

    @Override
    protected void onDestroy() {
        saveReturnOnce();
        releasePlayer();
        super.onDestroy();
    }

    /** Пишет позиции один раз на уход из активности (onPause → onStop → onDestroy). */
    private void saveReturnOnce() {
        if (returnSaved) return;
        returnSaved = true;
        saveReturn();
    }
}
