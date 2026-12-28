package com.niuniu.pan

import android.app.Activity
import android.os.Bundle
import android.widget.CheckBox
import android.widget.LinearLayout

// What a person turns to play a blocked domain, a move of the drive, or a payment. The tests give the same names as
// extras of the start: adb shell am start -n com.niuniu.pan.trial/com.niuniu.pan.Switches --ez old true
class Switches : Activity() {
    private val names = mapOf(
        "old" to "旧域名被封",
        "backup" to "两个备份地址被封",
        "moved" to "服务器已换到新域名（不能换回来）",
        "paid" to "订单已付款",
    )

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        val kept = Trial.kept(this)
        val given = intent.extras
        val list = LinearLayout(this)
        list.orientation = LinearLayout.VERTICAL
        for ((name, text) in names) {
            if (given?.containsKey(name) == true) kept.edit().putBoolean(name, given.getBoolean(name)).commit()
            val box = CheckBox(this)
            box.text = text
            box.textSize = 18f
            box.setPadding(24, 40, 24, 40)
            box.isChecked = kept.getBoolean(name, false)
            box.setOnCheckedChangeListener { _, on -> kept.edit().putBoolean(name, on).commit() }
            list.addView(box)
        }
        setContentView(list)
    }
}
