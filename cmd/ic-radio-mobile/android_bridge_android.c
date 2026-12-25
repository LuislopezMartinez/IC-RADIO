#include <jni.h>
#include "../../vendor/github.com/gen2brain/raylib-go/raylib/external/android/native_app_glue/android_native_app_glue.h"

extern struct android_app *GetAndroidApp(void);
extern void submit_radio_connection(JNIEnv *, jobject, jstring, jint, jint, jstring, jstring, jlong);

JNIEXPORT jint JNICALL JNI_OnLoad(JavaVM *vm, void *reserved) {
    (void)reserved;
    JNIEnv *env;
    if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK) return JNI_ERR;

    jclass type = (*env)->FindClass(env, "radio/ic/console/ConsoleActivity");
    if (type == NULL) return JNI_ERR;
    const JNINativeMethod methods[] = {
        {"connectToRadio", "(Ljava/lang/String;IILjava/lang/String;Ljava/lang/String;J)V",
            (void *)submit_radio_connection},
    };
    jint result = (*env)->RegisterNatives(env, type, methods, 1);
    (*env)->DeleteLocalRef(env, type);
    return result == JNI_OK ? JNI_VERSION_1_6 : JNI_ERR;
}

static JNIEnv *activity_env(ANativeActivity *activity, jboolean *attached) {
    JavaVM *vm = activity->vm;
    JNIEnv *env;
    jint status = (*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6);
    *attached = status == JNI_EDETACHED;
    if (*attached && (*vm)->AttachCurrentThread(vm, &env, NULL) == JNI_OK) return env;
    return status == JNI_OK ? env : NULL;
}

static void call_activity_void(const char *method) {
    ANativeActivity *activity = GetAndroidApp()->activity;
    jboolean attached;
    JNIEnv *env = activity_env(activity, &attached);
    if (env == NULL) return;
    jclass type = (*env)->GetObjectClass(env, activity->clazz);
    jmethodID call = (*env)->GetMethodID(env, type, method, "()V");
    if (call != NULL) (*env)->CallVoidMethod(env, activity->clazz, call);
    (*env)->DeleteLocalRef(env, type);
    if (attached) (*activity->vm)->DetachCurrentThread(activity->vm);
}

void show_connection_settings(void) { call_activity_void("showConnectionSettings"); }
void connect_last_radio(void) { call_activity_void("connectLastRadio"); }
void stop_rx_audio(void) { call_activity_void("stopRxAudio"); }
void stop_tx_microphone(void) { call_activity_void("stopTxMicrophone"); }

int start_tx_microphone(void) {
    ANativeActivity *activity = GetAndroidApp()->activity;
    jboolean attached;
    JNIEnv *env = activity_env(activity, &attached);
    if (env == NULL) return 0;
    jclass type = (*env)->GetObjectClass(env, activity->clazz);
    jmethodID call = (*env)->GetMethodID(env, type, "startTxMicrophone", "()Z");
    jboolean started = call != NULL && (*env)->CallBooleanMethod(env, activity->clazz, call);
    (*env)->DeleteLocalRef(env, type);
    if (attached) (*activity->vm)->DetachCurrentThread(activity->vm);
    return started != JNI_FALSE;
}

int read_tx_microphone(short *samples, int capacity) {
    ANativeActivity *activity = GetAndroidApp()->activity;
    jboolean attached;
    JNIEnv *env = activity_env(activity, &attached);
    if (env == NULL) return -1;
    jclass type = (*env)->GetObjectClass(env, activity->clazz);
    jmethodID call = (*env)->GetMethodID(env, type, "readTxMicrophone", "([S)I");
    jint count = -1;
    if (call != NULL) {
        jshortArray block = (*env)->NewShortArray(env, capacity);
        if (block != NULL) {
            count = (*env)->CallIntMethod(env, activity->clazz, call, block);
            if (count > 0) (*env)->GetShortArrayRegion(env, block, 0, count, samples);
            (*env)->DeleteLocalRef(env, block);
        }
    }
    (*env)->DeleteLocalRef(env, type);
    if (attached) (*activity->vm)->DetachCurrentThread(activity->vm);
    return count;
}

static int load_activity_int(const char *method) {
    ANativeActivity *activity = GetAndroidApp()->activity;
    jboolean attached;
    JNIEnv *env = activity_env(activity, &attached);
    if (env == NULL) return 0;
    jclass type = (*env)->GetObjectClass(env, activity->clazz);
    jmethodID call = (*env)->GetMethodID(env, type, method, "()I");
    int value = call != NULL ? (*env)->CallIntMethod(env, activity->clazz, call) : 0;
    (*env)->DeleteLocalRef(env, type);
    if (attached) (*activity->vm)->DetachCurrentThread(activity->vm);
    return value;
}

static void save_activity_int(const char *method, jint value) {
    ANativeActivity *activity = GetAndroidApp()->activity;
    jboolean attached;
    JNIEnv *env = activity_env(activity, &attached);
    if (env == NULL) return;
    jclass type = (*env)->GetObjectClass(env, activity->clazz);
    jmethodID call = (*env)->GetMethodID(env, type, method, "(I)V");
    if (call != NULL) (*env)->CallVoidMethod(env, activity->clazz, call, value);
    (*env)->DeleteLocalRef(env, type);
    if (attached) (*activity->vm)->DetachCurrentThread(activity->vm);
}

int load_ptt_mode(void) { return load_activity_int("loadPttMode"); }
void save_ptt_mode(jint mode) { save_activity_int("savePttMode", mode); }
int load_tx_gain(void) { return load_activity_int("loadTxGain"); }
void save_tx_gain(jint gain) { save_activity_int("saveTxGain", gain); }

void connection_finished(jlong attempt, jboolean connected) {
    ANativeActivity *activity = GetAndroidApp()->activity;
    jboolean attached;
    JNIEnv *env = activity_env(activity, &attached);
    if (env == NULL) return;
    jclass type = (*env)->GetObjectClass(env, activity->clazz);
    jmethodID call = (*env)->GetMethodID(env, type, "connectionFinished", "(JZ)V");
    if (call != NULL) (*env)->CallVoidMethod(env, activity->clazz, call, attempt, connected);
    (*env)->DeleteLocalRef(env, type);
    if (attached) (*activity->vm)->DetachCurrentThread(activity->vm);
}

int play_rx_audio(const float *samples, int count) {
    ANativeActivity *activity = GetAndroidApp()->activity;
    jboolean attached;
    JNIEnv *env = activity_env(activity, &attached);
    if (env == NULL) return 0;
    jclass type = (*env)->GetObjectClass(env, activity->clazz);
    jmethodID write = (*env)->GetMethodID(env, type, "playRxAudio", "([F)Z");
    jboolean playing = JNI_FALSE;
    if (write != NULL) {
        jfloatArray block = (*env)->NewFloatArray(env, count);
        if (block != NULL) {
            (*env)->SetFloatArrayRegion(env, block, 0, count, samples);
            playing = (*env)->CallBooleanMethod(env, activity->clazz, write, block);
            (*env)->DeleteLocalRef(env, block);
        }
    }
    (*env)->DeleteLocalRef(env, type);
    if (attached) (*activity->vm)->DetachCurrentThread(activity->vm);
    return playing != JNI_FALSE;
}

const char *jni_string(JNIEnv *env, jstring value) {
    return (*env)->GetStringUTFChars(env, value, NULL);
}

void release_jni_string(JNIEnv *env, jstring value, const char *text) {
    (*env)->ReleaseStringUTFChars(env, value, text);
}
