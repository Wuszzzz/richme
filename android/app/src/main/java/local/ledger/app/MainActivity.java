package local.ledger.app;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.util.Base64;
import android.webkit.JavascriptInterface;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.Toast;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.OutputStream;
import java.util.UUID;

/** Android host for the same RICHME H5; private files use Android's document picker. */
public final class MainActivity extends Activity {
    private static final int PICK_UPLOAD = 41, SAVE_DOWNLOAD = 42;
    private WebView web;
    private Uri server;
    private volatile boolean trustedPage;
    private ValueCallback<Uri[]> uploadCallback;
    private File downloadFile;
    private OutputStream downloadStream;
    private String downloadTicket, downloadName;
    private long expectedBytes, receivedBytes;
    private boolean choosingDownload;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout layout = new LinearLayout(this);
        layout.setOrientation(LinearLayout.VERTICAL);
        Button settings = new Button(this);
        settings.setText("RICHME · 服务器设置");
        settings.setOnClickListener(v -> configure());
        layout.addView(settings, new LinearLayout.LayoutParams(-1, -2));
        web = new WebView(this);
        WebSettings ws = web.getSettings();
        ws.setJavaScriptEnabled(true);
        ws.setDomStorageEnabled(true);
        ws.setAllowFileAccess(false);
        ws.setAllowContentAccess(true);
        ws.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        web.addJavascriptInterface(new Downloads(), "RichmeDownloads");
        web.setWebViewClient(new WebViewClient() {
            @Override public void onPageStarted(WebView view, String url, android.graphics.Bitmap icon) {
                trustedPage = sameServer(Uri.parse(url));
            }
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest req) {
                Uri url = req.getUrl();
                if (sameServer(url)) return false;
                if ("https".equalsIgnoreCase(url.getScheme())) {
                    try { startActivity(new Intent(Intent.ACTION_VIEW, url)); } catch (Exception ignored) { }
                }
                return true;
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override public boolean onShowFileChooser(WebView view, ValueCallback<Uri[]> callback, FileChooserParams params) {
                if (!trustedPage) { callback.onReceiveValue(null); return true; }
                if (uploadCallback != null) uploadCallback.onReceiveValue(null);
                uploadCallback = callback;
                Intent picker = new Intent(Intent.ACTION_OPEN_DOCUMENT);
                picker.addCategory(Intent.CATEGORY_OPENABLE);
                picker.setType("*/*");
                picker.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, params.getMode() == FileChooserParams.MODE_OPEN_MULTIPLE);
                try { startActivityForResult(picker, PICK_UPLOAD); }
                catch (Exception e) { uploadCallback.onReceiveValue(null); uploadCallback = null; }
                return true;
            }
        });
        layout.addView(web, new LinearLayout.LayoutParams(-1, 0, 1));
        setContentView(layout);
        String saved = getPreferences(MODE_PRIVATE).getString("server", "");
        if (saved.isEmpty()) configure(); else load(saved);
    }
    private boolean sameServer(Uri url) {
        return server != null && "https".equalsIgnoreCase(url.getScheme()) && url.getHost() != null
            && server.getHost().equalsIgnoreCase(url.getHost()) && port(server) == port(url);
    }
    private int port(Uri uri) { return uri.getPort() == -1 ? 443 : uri.getPort(); }
    private void configure() {
        EditText input = new EditText(this);
        input.setSingleLine(true);
        input.setHint("https://你的服务器域名");
        input.setText(getPreferences(MODE_PRIVATE).getString("server", ""));
        new AlertDialog.Builder(this).setTitle("RICHME 服务器").setView(input)
            .setPositiveButton("连接", (dialog, which) -> load(input.getText().toString().trim()))
            .setNegativeButton("取消", null).show();
    }
    private void load(String address) {
        Uri uri = Uri.parse(address);
        if (!"https".equalsIgnoreCase(uri.getScheme()) || uri.getHost() == null || uri.getUserInfo() != null
            || (uri.getPath() != null && !uri.getPath().isEmpty() && !uri.getPath().equals("/")) || uri.getQuery() != null || uri.getFragment() != null) {
            Toast.makeText(this, "请输入 HTTPS 服务器根地址", Toast.LENGTH_LONG).show(); return;
        }
        trustedPage = false;
        server = uri;
        getPreferences(MODE_PRIVATE).edit().putString("server", address).apply();
        web.loadUrl(address);
    }
    private synchronized void clearDownload() {
        try { if (downloadStream != null) downloadStream.close(); } catch (Exception ignored) { }
        if (downloadFile != null) downloadFile.delete();
        downloadStream = null; downloadFile = null; downloadTicket = null; choosingDownload = false;
    }
    private final class Downloads {
        @JavascriptInterface public String begin(String name, String mime, long size) {
            synchronized (MainActivity.this) {
                if (!trustedPage || choosingDownload || size < 0 || size > 512L * 1024 * 1024) return "";
                clearDownload();
                try {
                    downloadFile = File.createTempFile("richme-export-", ".tmp", getCacheDir());
                    downloadStream = new FileOutputStream(downloadFile);
                    downloadName = new File(name.replace('\\', '/')).getName();
                    if (downloadName.isEmpty()) downloadName = "richme-export";
                    expectedBytes = size; receivedBytes = 0;
                    downloadTicket = UUID.randomUUID().toString();
                    return downloadTicket;
                } catch (Exception e) { clearDownload(); return ""; }
            }
        }
        @JavascriptInterface public boolean write(String ticket, String base64) {
            synchronized (MainActivity.this) {
                if (!trustedPage || downloadTicket == null || !downloadTicket.equals(ticket) || downloadStream == null || base64.length() > 90000) return false;
                try {
                    byte[] bytes = Base64.decode(base64, Base64.DEFAULT);
                    if (receivedBytes + bytes.length > expectedBytes) { clearDownload(); return false; }
                    downloadStream.write(bytes); receivedBytes += bytes.length; return true;
                } catch (Exception e) { clearDownload(); return false; }
            }
        }
        @JavascriptInterface public boolean finish(String ticket) {
            synchronized (MainActivity.this) {
                if (!trustedPage || downloadTicket == null || !downloadTicket.equals(ticket) || receivedBytes != expectedBytes || downloadStream == null) return false;
                try { downloadStream.close(); downloadStream = null; choosingDownload = true; }
                catch (Exception e) { clearDownload(); return false; }
                runOnUiThread(() -> {
                    Intent picker = new Intent(Intent.ACTION_CREATE_DOCUMENT);
                    picker.addCategory(Intent.CATEGORY_OPENABLE);
                    picker.setType("application/octet-stream");
                    picker.putExtra(Intent.EXTRA_TITLE, downloadName);
                    try { startActivityForResult(picker, SAVE_DOWNLOAD); }
                    catch (Exception e) { clearDownload(); }
                });
                return true;
            }
        }
        @JavascriptInterface public void cancel(String ticket) {
            synchronized (MainActivity.this) { if (downloadTicket != null && downloadTicket.equals(ticket)) clearDownload(); }
        }
    }
    @Override protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request == PICK_UPLOAD && uploadCallback != null) {
            uploadCallback.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(result, data)); uploadCallback = null;
        }
        if (request == SAVE_DOWNLOAD) {
            if (result != RESULT_OK || data == null || data.getData() == null || downloadFile == null) { clearDownload(); return; }
            final File source = downloadFile;
            final Uri destination = data.getData();
            new Thread(() -> {
                try (FileInputStream in = new FileInputStream(source); OutputStream out = getContentResolver().openOutputStream(destination)) {
                    if (out == null) throw new java.io.IOException("no output");
                    byte[] bytes = new byte[64 * 1024]; int count;
                    while ((count = in.read(bytes)) != -1) out.write(bytes, 0, count);
                    runOnUiThread(() -> Toast.makeText(this, "已保存文件", Toast.LENGTH_SHORT).show());
                } catch (Exception e) { runOnUiThread(() -> Toast.makeText(this, "保存失败，请重试", Toast.LENGTH_LONG).show()); }
                finally { clearDownload(); }
            }).start();
        }
    }
    @Override public void onBackPressed() { if (web.canGoBack()) web.goBack(); else super.onBackPressed(); }
    @Override public void onDestroy() {
        if (uploadCallback != null) uploadCallback.onReceiveValue(null);
        clearDownload(); web.removeJavascriptInterface("RichmeDownloads"); web.destroy(); super.onDestroy();
    }
}
