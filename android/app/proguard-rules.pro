# Nothing in this app is loaded by reflection, so the default rules are enough.
# The encryption library (Tink, used by androidx.security) mentions compile-time-only annotations
# that are not shipped; telling R8 to ignore them is the documented fix.
-dontwarn com.google.errorprone.annotations.**
-dontwarn javax.annotation.**
-dontwarn javax.annotation.concurrent.**
